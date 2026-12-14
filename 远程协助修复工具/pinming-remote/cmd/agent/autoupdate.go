package main

// 自动更新：锁主机通常只装了 Agent，没人去点协助端的「立即更新」，所以服务自己升级。
// 版本以安装包为准：读 Inno 卸载项里的 DisplayVersion，和面板 /api/assist/latest 的
// setup 版本比（与协助端同一份清单、同一个安装包），只升不降，下载后强制校验 sha256。
// 安装：脚本里静默跑新 Setup（沿用上次选的组件），安装包自己停服务、覆盖、-install
// 重新注册并启动；脚本最后再 sc start 一次兜底，安装失败服务也不会一直停着。
// 不是用安装包装的（手工拷 exe 跑）不自动更新。

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"pinming-remote/internal/update"
)

const (
	innoUninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{8E1B2A64-9C1F-4A57-B0D6-52A3E7C4F9D1}_is1`
	updateMaxTries   = 3 // 同一版本装失败 3 次就不再试，等下一个版本
)

func updateDir() string {
	return filepath.Join(os.Getenv("ProgramData"), serviceName, "update")
}

// installedSetup 返回本机安装包版本和安装目录；没装过返回空串。
func installedSetup() (version, location string) {
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, innoUninstallKey, registry.QUERY_VALUE|view)
		if err != nil {
			continue
		}
		version, _, _ = k.GetStringValue("DisplayVersion")
		location, _, _ = k.GetStringValue("InstallLocation")
		k.Close()
		if version != "" {
			return version, location
		}
	}
	return "", ""
}

// updatePlan 检查一次：返回待安装版本（nil 表示不需要）和给日志看的原因。
func updatePlan() (*update.Info, string) {
	cur, loc := installedSetup()
	if cur == "" {
		return nil, "本机不是用安装包安装的，不自动更新"
	}
	if exe, err := os.Executable(); err == nil && loc != "" &&
		!strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(loc)) {
		return nil, fmt.Sprintf("当前程序不在安装目录 %s，不自动更新", loc)
	}
	info, err := update.Check(*apiBase, "setup", cur, 15*time.Second)
	if err != nil {
		return nil, "检查更新失败: " + err.Error()
	}
	if info == nil {
		return nil, fmt.Sprintf("已是最新（安装包 %s）", cur)
	}
	return info, fmt.Sprintf("发现新版本 %s（当前 %s）", info.Version, cur)
}

// autoUpdateLoop 服务启动 10~40 分钟后查第一次，之后每 24 小时一次；错开多台锁主机同时下载。
func autoUpdateLoop() {
	time.Sleep(10*time.Minute + time.Duration(rand.Int63n(int64(30*time.Minute))))
	for {
		if next := tryUpdate(); next > 0 {
			time.Sleep(next)
			continue
		}
		time.Sleep(24 * time.Hour)
	}
}

// tryUpdate 返回 >0 表示稍后重试的间隔。
func tryUpdate() time.Duration {
	stamp := time.Now().Format("01-02 15:04:05")
	info, why := updatePlan()
	fmt.Printf("[%s] 自动更新: %s\n", stamp, why)
	if info == nil {
		return 0
	}
	// 同机协助端开着会被安装包强制关掉，让它自己的更新提示处理，一小时后再看
	if processRunning("PinmingRemoteAssist.exe") {
		fmt.Printf("[%s] 自动更新: 本机协助端正在使用，1 小时后再试\n", stamp)
		return time.Hour
	}
	tries := readTries(info.Version)
	if tries >= updateMaxTries {
		fmt.Printf("[%s] 自动更新: %s 已失败 %d 次，跳过，等待下一个版本\n", stamp, info.Version, tries)
		return 0
	}
	writeTries(info.Version, tries+1)

	dir := updateDir()
	path, err := update.Download(info, dir, 30*time.Minute, nil)
	if err != nil {
		fmt.Printf("[%s] 自动更新: 下载失败: %v\n", stamp, err)
		return 2 * time.Hour
	}
	// 安装包名带中文，cmd 脚本按 OEM 代码页读，统一改成 ASCII 名
	setup := filepath.Join(dir, "agent-setup-"+info.Version+".exe")
	_ = os.Remove(setup)
	if err := os.Rename(path, setup); err != nil {
		fmt.Printf("[%s] 自动更新: 整理安装包失败: %v\n", stamp, err)
		return 2 * time.Hour
	}
	if err := launchSetup(setup); err != nil {
		fmt.Printf("[%s] 自动更新: 启动安装包失败: %v\n", stamp, err)
		return 2 * time.Hour
	}
	fmt.Printf("[%s] 自动更新: 已启动 %s 静默安装，服务将由安装包停止并重新注册启动（安装日志 %s）\n",
		stamp, info.Version, filepath.Join(dir, "setup.log"))
	return 24 * time.Hour
}

// launchSetup 写一个只含 ASCII 的 cmd 脚本并脱离服务进程运行：安装包会停掉本服务。
func launchSetup(setup string) error {
	dir := filepath.Dir(setup)
	script := filepath.Join(dir, "run-update.cmd")
	body := "@echo off\r\n" +
		"\"" + setup + "\" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- /agentupdate=1 /LOG=\"" + filepath.Join(dir, "setup.log") + "\"\r\n" +
		"sc start " + serviceName + " >nul 2>&1\r\n" +
		"del /q \"" + setup + "\" >nul 2>&1\r\n"
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		return err
	}
	cmd := exec.Command("cmd", "/C", script)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS | windows.CREATE_BREAKAWAY_FROM_JOB,
	}
	if err := cmd.Start(); err != nil {
		// 个别环境不允许脱离作业对象，去掉该标志再试
		cmd = exec.Command("cmd", "/C", script)
		cmd.Dir = dir
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
		}
		return cmd.Start()
	}
	return nil
}

func triesFile(ver string) string {
	return filepath.Join(updateDir(), "tries-"+ver)
}

func readTries(ver string) int {
	b, err := os.ReadFile(triesFile(ver))
	if err != nil {
		return 0
	}
	n := 0
	fmt.Sscanf(strings.TrimSpace(string(b)), "%d", &n)
	return n
}

func writeTries(ver string, n int) {
	_ = os.MkdirAll(updateDir(), 0o755)
	_ = os.WriteFile(triesFile(ver), []byte(fmt.Sprint(n)), 0o644)
}

func processRunning(name string) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), name) {
			return true
		}
	}
	return false
}

// checkUpdateOnce -checkupdate：现场手动查一次，只打印不安装。
func checkUpdateOnce() {
	cur, loc := installedSetup()
	fmt.Printf("Agent %s  安装包版本: %s  安装目录: %s\n", agentVer, orDash(cur), orDash(loc))
	fmt.Printf("更新源: %s/api/assist/latest\n", strings.TrimRight(*apiBase, "/"))
	_, why := updatePlan()
	fmt.Println(why)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
