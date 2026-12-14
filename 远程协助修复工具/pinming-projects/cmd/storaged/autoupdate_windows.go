//go:build windows

package main

// 服务自动更新：储存端是专机上常年开着的服务，没人去点「立即更新」就永远停在旧版。
// 服务每 30 分钟看一次，只在凌晨 2～5 点、没有进行中的上传时动手，一天最多查一次面板。
// 与界面「立即更新」用同一份清单（/api/projects/latest），只升不降，下载后强制校验 sha256。
//
//   安装版：静默跑新 Setup（带 /autoupdate=1，安装包不以 SYSTEM 身份开界面），
//           安装包自己停服务、覆盖、重新注册并启动服务。
//   绿色版：运行中的 exe 改名 .old、新 exe 顶上，再由脱离的脚本重启服务。
//
// 更新前设置界面开着，就写 .reopen 标记，新服务起来后在用户会话里重新打开；
// 没开着就写 .noreopen，避免绿色版的 .old 兜底规则半夜把界面弹出来。
// 安装包下载到 %ProgramData%\PinmingProjects\update（只有管理员可写），
// 不放用户可写目录，免得被调包后以 SYSTEM 身份执行。

import (
	"fmt"
	"log"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pinming-projects/internal/license"
	"pinming-projects/internal/update"
)

const autoUpdateMaxTries = 3

func autoUpdateDir() string {
	return filepath.Join(filepath.Dir(bootstrapPath()), "update")
}

// autoUpdateLoop 只在服务模式下运行。
func (rt *Runtime) autoUpdateLoop() {
	select {
	case <-rt.stop:
		return
	case <-time.After(5*time.Minute + time.Duration(rand.Int63n(int64(10*time.Minute)))):
	}
	checkedDay := ""
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	// 测试版不等凌晨：每半小时就查，方便直接测自动更新（有上传在进行时照样推后）
	beta := update.IsBeta(AppVersion)
	for {
		now := time.Now()
		day := now.Format("2006-01-02")
		if beta {
			rt.tryAutoUpdate()
		} else if now.Hour() >= 2 && now.Hour() < 5 && checkedDay != day {
			if done := rt.tryAutoUpdate(); done {
				checkedDay = day
			}
		}
		select {
		case <-rt.stop:
			return
		case <-t.C:
		}
	}
}

// tryAutoUpdate 返回 true 表示今天这一轮已有结论（已最新/已发起安装/放弃），false 表示稍后再试。
func (rt *Runtime) tryAutoUpdate() bool {
	if rt.st.Settings().NoAutoUpdate {
		return true
	}
	done, _ := rt.runUpdate(false)
	return done
}

// remoteUpdate 网站上点了「远程更新」：马上检查并安装，不等凌晨、不看「关闭自动更新」，结果报回网站。
func (rt *Runtime) remoteUpdate() {
	rt.updMu.Lock()
	if rt.updBusy {
		rt.updMu.Unlock()
		return
	}
	rt.updBusy = true
	rt.updMu.Unlock()
	defer func() {
		rt.updMu.Lock()
		rt.updBusy = false
		rt.updMu.Unlock()
	}()
	rt.setUpdateNote("收到远程更新，正在检查新版本")
	_, note := rt.runUpdate(true)
	rt.setUpdateNote(note)
}

// runUpdate 检查并安装新版本。force（远程更新）时不受失败次数限制。note 是给人看的结果。
func (rt *Runtime) runUpdate(force bool) (done bool, note string) {
	edition := update.DetectEdition()
	info, err := update.Check("", update.ChannelStorage, edition, AppVersion, 15*time.Second)
	if err != nil {
		log.Printf("自动更新: 检查失败: %v", err)
		return false, "检查更新失败：" + err.Error()
	}
	if info == nil {
		log.Printf("自动更新: 已是最新 %s（%s）", AppVersion, edition)
		return true, "已是最新版本 " + AppVersion
	}
	if rt.st.HasActiveUploads() {
		log.Printf("自动更新: 发现 %s，但有上传未完成，半小时后再看", info.Version)
		return false, "发现 " + info.Version + "，但有文件正在上传，等传完再点远程更新"
	}
	tries := readAutoUpdateTries(info.Version)
	if tries >= autoUpdateMaxTries && !force {
		log.Printf("自动更新: %s 已失败 %d 次，跳过，等待下一个版本", info.Version, tries)
		return true, ""
	}
	writeAutoUpdateTries(info.Version, tries+1)
	log.Printf("自动更新: 发现新版本 %s（当前 %s，%s），开始下载", info.Version, AppVersion, edition)

	exe, err := os.Executable()
	if err != nil {
		log.Printf("自动更新: 定位程序失败: %v", err)
		return true, "定位程序失败：" + err.Error()
	}
	if countProcesses(filepath.Base(exe)) > 1 {
		_ = update.WriteReopenMark(exe)
	} else {
		_ = os.WriteFile(exe+".noreopen", []byte("1"), 0o600)
	}

	if edition == update.EditionSetup {
		err = rt.autoUpdateSetup(info)
	} else {
		err = rt.autoUpdatePortable(info, exe)
	}
	if err != nil {
		update.ClearReopenMark(exe)
		_ = os.Remove(exe + ".noreopen")
		log.Printf("自动更新: %v", err)
		return false, "更新到 " + info.Version + " 失败：" + err.Error()
	}
	return true, "正在安装 " + info.Version + "，服务会自动重启"
}

func (rt *Runtime) autoUpdateSetup(info *update.Info) error {
	dir := autoUpdateDir()
	path, err := update.DownloadWith(info, rt.licenseHeader(), dir, 30*time.Minute, nil)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	// cmd 脚本按 OEM 代码页读，中文文件名改成 ASCII
	setup := filepath.Join(dir, "storage-setup-"+info.Version+".exe")
	_ = os.Remove(setup)
	if err := os.Rename(path, setup); err != nil {
		return fmt.Errorf("整理安装包失败: %w", err)
	}
	logPath := filepath.Join(dir, "setup.log")
	script := "@echo off\r\n" +
		`"` + setup + `" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- /autoupdate=1 /LOG="` + logPath + `"` + "\r\n" +
		"sc start " + serviceName + " >nul 2>&1\r\n" +
		`del /q "` + setup + `" >nul 2>&1` + "\r\n"
	if err := launchDetachedScript(dir, script); err != nil {
		return fmt.Errorf("启动安装包失败: %w", err)
	}
	log.Printf("自动更新: 已启动 %s 静默安装，服务将由安装包停止并重新启动（安装日志 %s）", info.Version, logPath)
	return nil
}

func (rt *Runtime) autoUpdatePortable(info *update.Info, exe string) error {
	path, err := update.DownloadWith(info, rt.licenseHeader(), filepath.Dir(exe), 30*time.Minute, nil)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	// 运行中的 exe 允许改名：当前程序变 .old，新程序顶上原路径，重启服务即生效
	if _, err := update.ApplyPortable(path); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("替换程序失败: %w", err)
	}
	script := "@echo off\r\n" +
		"net stop " + serviceName + " >nul 2>&1\r\n" +
		"ping -n 3 127.0.0.1 >nul\r\n" +
		"net start " + serviceName + " >nul 2>&1\r\n"
	if err := launchDetachedScript(autoUpdateDir(), script); err != nil {
		_ = update.RollbackPortable(exe)
		return fmt.Errorf("重启服务失败，已回滚: %w", err)
	}
	log.Printf("自动更新: 已换上 %s，正在重启服务", info.Version)
	return nil
}

// launchDetachedScript 写脚本并脱离服务进程运行：脚本会停掉本服务，不能跟着一起被带走。
func launchDetachedScript(dir, body string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	script := filepath.Join(dir, "run-update.cmd")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		return err
	}
	start := func(flags uint32) error {
		cmd := exec.Command("cmd", "/C", script)
		cmd.Dir = dir
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		return cmd.Start()
	}
	base := uint32(windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS)
	if err := start(base | windows.CREATE_BREAKAWAY_FROM_JOB); err != nil {
		return start(base) // 个别环境不允许脱离作业对象
	}
	return nil
}

func readAutoUpdateTries(ver string) int {
	b, err := os.ReadFile(filepath.Join(autoUpdateDir(), "tries-"+ver))
	if err != nil {
		return 0
	}
	n := 0
	fmt.Sscanf(strings.TrimSpace(string(b)), "%d", &n)
	return n
}

func writeAutoUpdateTries(ver string, n int) {
	_ = os.MkdirAll(autoUpdateDir(), 0o700)
	_ = os.WriteFile(filepath.Join(autoUpdateDir(), "tries-"+ver), []byte(fmt.Sprint(n)), 0o600)
}

// countProcesses 同名进程个数（服务自己算一个，设置界面开着就是 2 个以上）。
func countProcesses(name string) int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	n := 0
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), name) {
			n++
		}
	}
	return n
}

// licenseHeader 储存端安装包受下载门槛管：带本机授权（安装 ID + 续票令牌）下载；没激活时为空，面板会拒绝。
func (rt *Runtime) licenseHeader() map[string]string {
	f, err := license.Load(rt.st.Root())
	if err != nil || f == nil || f.RefreshToken == "" || f.InstallID == "" {
		return nil
	}
	return map[string]string{"X-Storaged-Install": f.InstallID, "X-Storaged-Refresh": f.RefreshToken}
}
