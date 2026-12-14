package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/remoteassist"
)

type RemoteState struct {
	Enabled bool   `json:"enabled"`
	Ready   bool   `json:"ready"`
	ID      string `json:"id"`
	// Password is this PC's permanent connection password, set on the
	// boot-time service; Service reports that service is installed and current.
	Password string `json:"password"`
	Service  bool   `json:"service"`
	Version  string `json:"version"`
	Message  string `json:"message"`
}

type RemoteResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

func remoteDir() string { return filepath.Join(filepath.Dir(configPath()), "remote-desktop") }

func (a *App) RemoteStatus() RemoteState {
	s := RemoteState{Enabled: true, Version: remoteassist.Version}
	if !s.Enabled {
		return s
	}
	if err := remoteassist.Verify(remoteDir()); err != nil {
		if os.IsNotExist(err) {
			s.Message = "首次使用请点「准备远程组件」，会先清理电脑上的官方 RustDesk，再安装XT远程组件。"
		} else {
			s.Message = err.Error()
		}
		return s
	}
	s.Ready = true
	s.Service = remoteassist.ServiceReady(remoteDir()) && remoteassist.ConsoleOnly()
	if s.Service {
		s.Password = remoteassist.LoadPassword(remoteDir())
	}
	id, err := remoteassist.DeviceID(remoteDir())
	s.ID = id
	switch {
	case err != nil:
		s.Message = err.Error()
	case !s.Service:
		s.Message = "后台服务还没安装：点「开启远程协助」完成安装（会弹一次管理员确认），之后开机自动在线。"
	case s.Password == "":
		s.Message = "后台服务已安装。点「开启远程协助」生成连接密码。"
	default:
		s.Message = "已开机自动在线。把设备码和连接密码发给对方，对方在XT远程修复助手里输入即可连接，不用打开远程窗口。"
	}
	return s
}

func (a *App) remoteAction(fn func() error, success string) RemoteResult {
	if !a.remoteMu.TryLock() {
		return RemoteResult{Message: "远程组件正在处理中，请等待完成"}
	}
	defer a.remoteMu.Unlock()
	if err := fn(); err != nil {
		return RemoteResult{Message: err.Error()}
	}
	return RemoteResult{OK: true, Message: success}
}

func (a *App) PrepareRemote() RemoteResult {
	return a.remoteAction(func() error {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
		defer cancel()
		in := remoteassist.Installer{Progress: func(done, total int64) {
			runtime.EventsEmit(a.ctx, "remote:progress", map[string]int64{"done": done, "total": total})
		}}
		if err := in.Install(ctx, remoteDir(), a.GetConfig().ApiBase); err != nil {
			return err
		}
		return ensureOfficialRemoved()
	}, "XT远程组件已就绪，后台服务已安装，开机自动在线。设备码和连接密码见上方。")
}

func (a *App) ImportRemote() RemoteResult {
	return a.remoteAction(func() error {
		path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
			Title:   "导入 " + remoteassist.ZipName,
			Filters: []runtime.FileFilter{{DisplayName: "XT远程组件包", Pattern: "*.zip"}},
		})
		if err != nil {
			return err
		}
		if path == "" {
			return errors.New("已取消导入")
		}
		if err := remoteassist.Import(remoteDir(), path); err != nil {
			return err
		}
		return ensureOfficialRemoved()
	}, "组件包校验并导入成功。")
}

// EnableRemote installs the service and sets the connection password, so this
// PC can be reached with the code and password shown in the assist window.
func (a *App) EnableRemote() RemoteResult {
	return a.remoteAction(ensureOfficialRemoved, "远程协助已开启：开机自动在线，把设备码和连接密码发给对方即可。")
}

// ResetRemotePassword replaces the connection password (one UAC prompt);
// anyone holding the old password can no longer connect.
func (a *App) ResetRemotePassword() RemoteResult {
	return a.remoteAction(func() error {
		if !remoteassist.ServiceReady(remoteDir()) || !remoteassist.ConsoleOnly() {
			return errors.New("请先点「开启远程协助」")
		}
		return setPassword(remoteDir(), remoteassist.NewPassword())
	}, "连接密码已更换，旧密码立即失效。")
}

func (a *App) OpenRemote() RemoteResult {
	return a.remoteAction(func() error {
		if err := ensureOfficialRemoved(); err != nil {
			return err
		}
		return remoteassist.Start(remoteDir())
	}, "已打开远程协助窗口；可在其中设置密码、接收申请或结束协助。")
}

func (a *App) ConnectRemote(code, mode, password string) RemoteResult {
	return a.remoteAction(func() error {
		args, err := remoteassist.ConnectArgs(code, mode, strings.TrimSpace(password))
		if err != nil {
			return err
		}
		if self, err := remoteassist.DeviceID(remoteDir()); err == nil {
			peer, _ := remoteassist.NormalizeID(code)
			if self == peer {
				return errors.New("请输入对方设备码，不能连接本机设备码")
			}
		}
		if err := ensureOfficialRemoved(); err != nil {
			return err
		}
		return remoteassist.Start(remoteDir(), args...)
	}, map[bool]string{true: "正在连接，对方画面会在新窗口打开。", false: "已向对方发出申请：对方屏幕右下角会弹出接受窗口。你这边弹出的密码框不用填，等对方点接受即可。"}[mode == "password"])
}

func (a *App) RemoteOfficialPage() {
	runtime.BrowserOpenURL(a.ctx, strings.TrimRight(a.GetConfig().ApiBase, "/")+"/downloads/"+remoteassist.ZipName)
}
func (a *App) RemoteSourcePage() { runtime.BrowserOpenURL(a.ctx, remoteassist.SourceURL) }

// ensureOfficialRemoved prepares this PC once: removes the official RustDesk
// (its processes, per-user files and the installed copy with its service) and
// installs the Pinming build as a boot-time service, so the device is online
// without anyone opening the remote window (chosen by the operator on
// 2026-10-23). One UAC prompt covers both. Connections still need the
// recipient's consent or the fixed password set in the remote window.
//
// The same prompt sets the permanent connection password shown in the assist
// window, so nobody has to open the RustDesk window to read or set one.
func ensureOfficialRemoved() error {
	dir := remoteDir()
	if !remoteassist.Cleaned(dir) {
		remoteassist.CleanupUser(dir)
	}
	pw := remoteassist.LoadPassword(dir)
	if remoteassist.OfficialInstalled() || !remoteassist.ServiceReady(dir) || !remoteassist.ConsoleOnly() {
		if pw == "" {
			pw = remoteassist.NewPassword()
		}
		if err := runElevated(remoteassist.TaskSetup, dir, pw); err != nil {
			return err
		}
		if err := remoteassist.SavePassword(dir, pw); err != nil {
			return errors.New("连接密码已设置但保存失败：" + err.Error())
		}
	} else if pw == "" {
		if err := setPassword(dir, remoteassist.NewPassword()); err != nil {
			return err
		}
	}
	if remoteassist.Cleaned(dir) {
		return nil
	}
	return remoteassist.FinishCleanup(dir)
}

func setPassword(dir, pw string) error {
	if err := runElevated(remoteassist.TaskPassword, pw); err != nil {
		return err
	}
	if err := remoteassist.SavePassword(dir, pw); err != nil {
		return errors.New("连接密码已设置但保存失败：" + err.Error())
	}
	return nil
}

// runElevated runs a remote task with administrator rights: directly when
// already elevated, otherwise through one UAC prompt.
func runElevated(task string, args ...string) error {
	if elevate.IsElevated() {
		return remoteTask(task, args)
	}
	res, err := elevate.Run(task, args, 6*time.Minute)
	if err != nil {
		return errors.New("远程后台服务需要管理员权限：" + err.Error())
	}
	if !res.Ok {
		return errors.New(res.Message)
	}
	return nil
}

func remoteTask(task string, args []string) error {
	switch {
	case task == remoteassist.TaskSetup && len(args) == 2:
		if remoteassist.OfficialInstalled() {
			if err := remoteassist.UninstallOfficial(); err != nil {
				return err
			}
		}
		if err := remoteassist.InstallService(args[0]); err != nil {
			return err
		}
		if err := remoteassist.SetConsoleOnly(); err != nil {
			return err
		}
		return remoteassist.SetPassword(args[1])
	case task == remoteassist.TaskPassword && len(args) == 1:
		return remoteassist.SetPassword(args[0])
	}
	return errors.New("远程任务参数缺失")
}

func handleRemoteElevated(t *elevate.Task) bool {
	if t.Name != remoteassist.TaskSetup && t.Name != remoteassist.TaskPassword {
		return false
	}
	if err := remoteTask(t.Name, t.Args); err != nil {
		_ = elevate.WriteResult(t.ResultPath, false, err.Error())
	} else {
		_ = elevate.WriteResult(t.ResultPath, true, "远程后台服务已就绪")
	}
	return true
}
