//go:build windows

package main

// 系统相关：注册表查安装、以管理员身份运行安装包/卸载程序并等它结束、打开程序。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/winsys"
)

const uninstallRoot = `Software\Microsoft\Windows\CurrentVersion\Uninstall`

type regView struct {
	root  registry.Key
	flags uint32
}

var regViews = []regView{
	{registry.LOCAL_MACHINE, registry.WOW64_64KEY},
	{registry.LOCAL_MACHINE, registry.WOW64_32KEY},
	{registry.CURRENT_USER, 0},
}

// findInstalled key 是卸载项名（Inno 为 {AppId}_is1）；为空时按显示名称开头找。
func findInstalled(key, name string) installed {
	if key == "" && name == "" {
		return installed{}
	}
	for _, v := range regViews {
		if key != "" {
			if r, ok := readUninstall(v, uninstallRoot+`\`+key); ok {
				return r
			}
			continue
		}
		k, err := registry.OpenKey(v.root, uninstallRoot, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE|v.flags)
		if err != nil {
			continue
		}
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, s := range subs {
			if r, ok := readUninstall(v, uninstallRoot+`\`+s); ok && strings.HasPrefix(r.Name, name) {
				return r
			}
		}
	}
	return installed{}
}

func readUninstall(v regView, path string) (installed, bool) {
	k, err := registry.OpenKey(v.root, path, registry.QUERY_VALUE|v.flags)
	if err != nil {
		return installed{}, false
	}
	defer k.Close()
	get := func(n string) string { s, _, _ := k.GetStringValue(n); return strings.TrimSpace(s) }
	r := installed{Found: true, Name: get("DisplayName"), Version: get("DisplayVersion"), Location: get("InstallLocation"), Uninstall: get("UninstallString"), Icon: get("DisplayIcon")}
	if r.Name == "" && r.Uninstall == "" {
		return installed{}, false
	}
	return r, true
}

// runAdmin 以管理员身份执行盒子自己的任务（已是管理员就直接执行），等它结束。
func runAdmin(task string, args []string, timeout time.Duration) error {
	if elevate.IsElevated() {
		return doTask(task, args)
	}
	r, err := elevate.Run(task, args, timeout)
	if err != nil {
		return err
	}
	if !r.Ok {
		return errors.New(r.Message)
	}
	return nil
}

// handleElevated 管理员子进程：执行任务、写结果文件。
func handleElevated(t *elevate.Task) {
	err := doTask(t.Name, t.Args)
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	_ = elevate.WriteResult(t.ResultPath, err == nil, msg)
}

func doTask(name string, args []string) error {
	switch name {
	case "box-relay-service":
		return setRelayEnabledAdmin(args)
	case "xt-engine-enable", "xt-engine-disable", "box-remote-enable", "box-remote-disable", "box-remote-password":
		return boxRemoteAdmin(name, args)
	case "box-app-stop-service":
		return stopServiceAdmin(args)
	case "box-zt-pause":
		return pauseNetworkAdmin(args)
	case "box-zt-start":
		if len(args) != 0 {
			return errors.New("参数无效")
		}
		return startNetworkServiceAdmin()
	case "box-zt-auth":
		winsys.SaveZeroTierToken()
		return nil
	case "box-zt-network":
		return changeNetworkAdmin(args)
	case "box-zt-moon":
		if len(args) != 1 {
			return errors.New("加入 Moon 的参数无效")
		}
		return orbitNetworkMoon(args[0], winsys.RunZeroTierCli)
	case "box-install":
		// 安装包路径、形态、静默参数、目标目录、清单校验值。
		if len(args) != 5 {
			return errors.New("参数不对")
		}
		return runInstaller(args[0], args[1], args[2], args[3], args[4])
	case "box-uninstall":
		// args: 卸载项名、显示名称开头、静默参数。卸载命令在管理员进程里重新从注册表读，不接收外面传的命令行
		if len(args) != 3 {
			return errors.New("参数不对")
		}
		inst := findInstalled(args[0], args[1])
		if !inst.Found || inst.Uninstall == "" {
			return errors.New("没找到卸载程序，可能已经卸载了")
		}
		exe, line := uninstallCommand(inst.Uninstall, args[2])
		return runWait(exe, line, 20*time.Minute)
	case "box-fix-run":
		// args: 软件 key、卸载项名、显示名称开头、程序名。本机级开机自启从绿色版改到安装版
		if len(args) != 4 {
			return errors.New("参数不对")
		}
		return fixPortableAdmin(args[0], args[1], args[2], args[3])
	}
	return errors.New("未知的管理员任务: " + name)
}

// Verify a private copy before running it with administrator privileges. The
// download directory can be writable by other users.
func runInstaller(path, kind, extra, target, expectedHash string) error {
	ext := ".exe"
	if kind == "msi" {
		ext = ".msi"
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ext) {
		return errors.New("安装包路径或类型不正确")
	}
	if target != "" {
		var err error
		target, err = normalizeLocation(target)
		if err != nil {
			return err
		}
		extra += " " + windows.EscapeArg("/DIR="+target)
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return err
	}
	staging, err := os.MkdirTemp(programFiles, "XTBox-setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	setup := filepath.Join(staging, "setup"+ext)
	if err := stageInstaller(path, setup, expectedHash); err != nil {
		return err
	}
	line := windows.EscapeArg(setup) + " " + extra
	if kind == "msi" {
		systemDir, err := windows.GetSystemDirectory()
		if err != nil {
			return err
		}
		msi := filepath.Join(systemDir, "msiexec.exe")
		return runWaitIn(staging, msi, windows.EscapeArg(msi)+" /i "+line, 20*time.Minute)
	}
	return runWaitIn(staging, setup, line, 20*time.Minute)
}

func stageInstaller(source, dest, expectedHash string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, hash), in)
	if err := errors.Join(copyErr, out.Close()); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expectedHash) {
		return errors.New("安装包校验失败，请重新下载")
	}
	return nil
}

// runWait 按原样命令行启动并等结束。0、3010（要重启）、1641（已安排重启）算成功。
func runWait(exe, cmdline string, timeout time.Duration) error {
	return runWaitIn("", exe, cmdline, timeout)
}

func runWaitIn(dir, exe, cmdline string, timeout time.Duration) error {
	cmd := exec.Command(exe)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmdline}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动失败：%v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return nil
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			switch ee.ExitCode() {
			case 3010, 1641:
				return nil
			case 1602, 1223:
				return errors.New("已取消")
			case 5:
				return errors.New("被拒绝：请先关掉正在运行的程序再试")
			}
			return fmt.Errorf("没有成功（返回码 %d）", ee.ExitCode())
		}
		return err
	case <-time.After(timeout):
		return errors.New("等待超时")
	}
}

// openPath 用资源管理器的方式打开程序（程序要管理员时由它自己弹 UAC）。
func openPath(exe string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	f, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err := windows.ShellExecute(0, verb, f, nil, dir, windows.SW_SHOWNORMAL); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("已取消")
		}
		return err
	}
	return nil
}
