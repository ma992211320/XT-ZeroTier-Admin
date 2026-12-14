//go:build windows

package printsvc

// 服务自动更新：打印机电脑常年开着，没人去点更新。
// 测试版每 30 分钟查一次，正式版每 6 小时查一次；有作业正在收时推后。
// 只升不降，强制校验 sha256。
//   安装版：静默跑新 Setup（/autoupdate=1，不开界面），安装包自己停服务、覆盖、再启动。
//   绿色版：运行中的 exe 改名 .old、新 exe 顶上，再由脱离的脚本重启服务。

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

	"golang.org/x/sys/windows"

	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
)

const autoUpdateMaxTries = 3

func autoUpdateLoop(spec Spec, rt *rprint.Runtime, stop <-chan struct{}) {
	if rprint.PaidEdition {
		return
	}
	select {
	case <-stop:
		return
	case <-time.After(3*time.Minute + time.Duration(rand.Int63n(int64(5*time.Minute)))):
	}
	every := 6 * time.Hour
	if update.IsBeta(spec.Version) {
		every = 30 * time.Minute
	}
	for {
		next := every
		if _, err := TryUpdate(spec, rt, false); err != nil {
			log.Printf("自动更新: %v", err)
			next = 10 * time.Minute
		}
		select {
		case <-stop:
			return
		case <-time.After(next):
		}
	}
}

// TryUpdate 查到新版本就下载安装。返回新版本号（已是最新返回空串）。
// manual=true 是用户点了「立即更新」：不受失败次数限制。
func TryUpdate(spec Spec, rt *rprint.Runtime, manual bool) (string, error) {
	if rprint.PaidEdition {
		return "", nil
	}
	edition := update.DetectEdition()
	if spec.SetupOnly && edition != update.EditionSetup {
		return "", nil
	}
	info, err := update.Check("", spec.Channel, edition, spec.Version, 15*time.Second)
	if err != nil {
		return "", fmt.Errorf("检查失败: %w", err)
	}
	if info == nil {
		return "", nil
	}
	if rt != nil && rt.Busy() > 0 {
		return "", fmt.Errorf("发现 %s，但正在收打印作业，稍后再试", info.Version)
	}
	if !manual {
		tries := readTries(info.Version)
		if tries >= autoUpdateMaxTries {
			return "", nil
		}
		writeTries(info.Version, tries+1)
	}
	log.Printf("自动更新: 发现新版本 %s（当前 %s，%s），开始下载", info.Version, spec.Version, edition)
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if edition == update.EditionSetup {
		err = updateSetup(spec, info)
	} else {
		err = updatePortable(spec, info, exe)
	}
	if err != nil {
		return "", err
	}
	return info.Version, nil
}

func updateSetup(spec Spec, info *update.Info) error {
	dir := updateDir()
	path, err := update.Download(info, dir, 30*time.Minute, nil)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	// cmd 脚本按 OEM 代码页读，中文文件名改成 ASCII
	setup := filepath.Join(dir, spec.SetupBase+info.Version+".exe")
	_ = os.Remove(setup)
	if err := os.Rename(path, setup); err != nil {
		return fmt.Errorf("整理安装包失败: %w", err)
	}
	logPath := filepath.Join(dir, "setup.log")
	script := "@echo off\r\n" +
		`"` + setup + `" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- /autoupdate=1 /LOG="` + logPath + `"` + "\r\n" +
		"sc start " + spec.Name + " >nul 2>&1\r\n" +
		`del /q "` + setup + `" >nul 2>&1` + "\r\n"
	if err := LaunchDetachedScript(dir, script); err != nil {
		return fmt.Errorf("启动安装包失败: %w", err)
	}
	log.Printf("自动更新: 已启动 %s 静默安装", info.Version)
	return nil
}

func updatePortable(spec Spec, info *update.Info, exe string) error {
	path, err := update.Download(info, filepath.Dir(exe), 30*time.Minute, nil)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	if _, err := update.ApplyPortable(path); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("替换程序失败: %w", err)
	}
	script := "@echo off\r\n" +
		"net stop " + spec.Name + " >nul 2>&1\r\n" +
		"ping -n 3 127.0.0.1 >nul\r\n" +
		"net start " + spec.Name + " >nul 2>&1\r\n"
	if err := LaunchDetachedScript(updateDir(), script); err != nil {
		_ = update.RollbackPortable(exe)
		return fmt.Errorf("重启服务失败，已回滚: %w", err)
	}
	log.Printf("自动更新: 已换上 %s，正在重启服务", info.Version)
	return nil
}

// LaunchDetachedScript 写脚本并脱离服务进程运行：脚本会停掉本服务，不能跟着一起被带走。
func LaunchDetachedScript(dir, body string) error {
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
		return start(base)
	}
	return nil
}

func readTries(ver string) int {
	b, err := os.ReadFile(filepath.Join(updateDir(), "tries-"+ver))
	if err != nil {
		return 0
	}
	n := 0
	fmt.Sscanf(strings.TrimSpace(string(b)), "%d", &n)
	return n
}

func writeTries(ver string, n int) {
	_ = os.MkdirAll(updateDir(), 0o700)
	_ = os.WriteFile(filepath.Join(updateDir(), "tries-"+ver), []byte(fmt.Sprint(n)), 0o600)
}
