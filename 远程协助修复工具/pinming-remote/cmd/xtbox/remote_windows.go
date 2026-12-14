//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"pinming-remote/internal/remoteassist"
)

type RemoteState struct {
	Registration string `json:"registration"`
	Ready        bool   `json:"ready"`
	Running      bool   `json:"running"`
	Background   bool   `json:"background"`
	ID           string `json:"id"`
	HasPassword  bool   `json:"hasPassword"`
	Version      string `json:"version"`
	Message      string `json:"message"`
}
type RemoteResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Reuse the stable assistant's component and DPAPI password; never move the
// engine's service configuration or silently remove another remote product.
func boxRemoteDir() string {
	return filepath.Join(os.Getenv("APPDATA"), "PinmingRemoteAssist", "remote-desktop")
}

func (a *App) RemoteStatus() RemoteState {
	a.remoteMu.Lock()
	defer a.remoteMu.Unlock()
	s := RemoteState{Registration: "unknown", Version: remoteassist.Version + "-" + remoteassist.Build}
	if a.HasHostedRemoteEngine() {
		s.Version = AppVersion
		engine, err := installedXTEngine()
		if err != nil {
			s.Message = err.Error()
			return s
		}
		s.Ready = true
		s.Running, s.Background, err = remoteassist.XTServiceState(engine)
		if err != nil {
			s.Message = err.Error()
			return s
		}
		if !s.Running {
			s.Message = "XT 后台协助已停止"
			return s
		}
		idCtx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(idCtx, engine, "--get-id")
		cmd.Dir = filepath.Dir(engine)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		output, err := cmd.Output()
		if err != nil {
			s.Message = "暂时无法读取 XT 设备 ID"
			return s
		}
		s.ID, err = remoteassist.ParseDeviceIDOutput(string(output))
		if err != nil {
			s.Message = err.Error()
			return s
		}
	} else {
		if err := remoteassist.Verify(boxRemoteDir()); err != nil {
			s.Message = "首次使用请启用远程协助，盒子会自动准备组件。"
			return s
		}
		s.Ready = true
		running, background, err := remoteassist.ManagedServiceState()
		if err != nil {
			s.Message = err.Error()
			return s
		}
		s.Running = running
		s.Background = background
		if !running {
			s.Message = "后台远程协助已停止，本机当前不接受远程连接。"
			return s
		}
		if !remoteassist.ManagedComponentMatches(boxRemoteDir()) {
			s.Ready = false
			s.Message = "已检测到旧远程组件，请先完成当前会话，再点击启用远程协助更新组件。"
			return s
		}
		s.ID, err = remoteassist.DeviceID(boxRemoteDir())
		if err != nil {
			s.Message = "设备 ID 尚未就绪，请稍后刷新。"
			return s
		}
		s.HasPassword = remoteassist.HasSavedPassword(boxRemoteDir())
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	online, registrationErr := remoteassist.RegistrationOnline(ctx, "zero.kj1001.top:21115", s.ID)
	if registrationErr == nil {
		if online {
			s.Registration = "online"
		} else {
			s.Registration = "offline"
		}
	}

	s.Message = "后台服务正在运行，暂时无法确认公网注册状态，请检查网络后刷新。"
	if s.Registration == "online" {
		s.Message = "本机已向 XT 公网服务器注册在线；实际连接仍需要对方确认或正确密码。"
	}
	if s.Registration == "offline" {
		s.Message = "后台服务正在运行，但公网注册离线，当前可能无法接收远程连接。"
	}
	return s
}
func (a *App) remoteOperation(fn func() error, message string) RemoteResult {
	if !a.remoteMu.TryLock() {
		return RemoteResult{Message: "远程组件正在处理中，请稍候"}
	}
	defer a.remoteMu.Unlock()
	if err := fn(); err != nil {
		return RemoteResult{Message: err.Error()}
	}
	return RemoteResult{OK: true, Message: message}
}
func (a *App) EnableRemote() RemoteResult {
	if a.HasHostedRemoteEngine() {
		return a.remoteOperation(func() error { return runAdmin("xt-engine-enable", nil, 2*time.Minute) }, "XT 后台协助已启用")
	}
	return a.remoteOperation(func() error {
		ctx, cancel := context.WithTimeout(a.ctx, 6*time.Minute)
		defer cancel()
		in := remoteassist.Installer{Progress: func(done, total int64) {
			runtime.EventsEmit(a.ctx, "box:remote-progress", map[string]int64{"done": done, "total": total})
		}}
		archive, err := in.PrepareManagedPackage(ctx, boxRemoteDir(), apiBase)
		if err != nil {
			return err
		}
		if remoteassist.Verify(boxRemoteDir()) != nil {
			if err = remoteassist.Import(boxRemoteDir(), archive); err != nil {
				return err
			}
		}
		pw := remoteassist.LoadPassword(boxRemoteDir())
		if pw == "" {
			pw = remoteassist.NewPassword()
		}
		if err := remotePasswordTask("box-remote-enable", []string{archive}, pw, 8*time.Minute); err != nil {
			return err
		}
		return remoteassist.SavePassword(boxRemoteDir(), pw)
	}, "远程协助已启用，关闭盒子后仍可接收连接。")
}
func (a *App) DisableRemote() RemoteResult {
	if a.HasHostedRemoteEngine() {
		return a.remoteOperation(func() error { return runAdmin("xt-engine-disable", nil, time.Minute) }, "XT 后台协助已停用")
	}
	return a.remoteOperation(func() error { return runAdmin("box-remote-disable", nil, time.Minute) }, "后台协助已停用；开机后也不会自动接受连接。")
}
func (a *App) RevealRemotePassword() (string, error) {
	if a.HasHostedRemoteEngine() {
		return "", errors.New("XT 安全密码不支持显示，请在设置 → 安全中修改")
	}
	a.remoteMu.Lock()
	defer a.remoteMu.Unlock()
	running, _, err := remoteassist.ManagedServiceState()
	if err != nil {
		return "", err
	}
	if !running {
		return "", errors.New("后台协助已停止")
	}
	password := remoteassist.LoadPassword(boxRemoteDir())
	if password == "" {
		return "", errors.New("无法读取当前 Windows 用户保存的密码")
	}
	return password, nil
}
func (a *App) ResetRemotePassword() RemoteResult {
	if a.HasHostedRemoteEngine() {
		return RemoteResult{Message: "请在设置 → 安全中设置 XT 安全密码"}
	}
	return a.remoteOperation(func() error {
		running, _, err := remoteassist.ManagedServiceState()
		if err != nil {
			return err
		}
		if !running {
			return errors.New("请先启用远程协助")
		}
		pw := remoteassist.NewPassword()
		if err := remotePasswordTask("box-remote-password", nil, pw, 6*time.Minute); err != nil {
			return err
		}
		return remoteassist.SavePassword(boxRemoteDir(), pw)
	}, "连接密码已更换，旧密码已失效。")
}
func (a *App) ConnectRemote(code, mode, password, kind string) RemoteResult {
	return a.remoteOperation(func() error {
		args, err := remoteConnectArgs(code, mode, strings.TrimSpace(password), kind)
		if err != nil {
			return err
		}
		if !remoteassist.ManagedComponentMatches(boxRemoteDir()) {
			return errors.New("请先启用远程协助完成组件准备")
		}
		self, err := remoteassist.DeviceID(boxRemoteDir())
		if err != nil {
			return errors.New("请先启用远程协助并等待本机 ID 就绪")
		}
		peer, _ := remoteassist.NormalizeID(code)
		if peer == self {
			return errors.New("不能连接本机设备 ID")
		}
		running, _, err := remoteassist.ManagedServiceState()
		if err != nil {
			return err
		}
		if !running {
			return errors.New("请先启用远程协助")
		}
		if err := remoteassist.Start(boxRemoteDir(), args...); err != nil {
			return err
		}
		// Record an attempt, never claim that authentication or connection succeeded.
		return recordRemoteAttempt(filepath.Join(dataDir(), "remote-history.json"), peer, kind)
	}, "已发起连接，请在会话窗口完成授权；这里只记录发起时间。")
}
func (a *App) RemoteHistory() ([]remotePeer, error) {
	a.remoteMu.Lock()
	defer a.remoteMu.Unlock()
	return loadRemoteHistory(filepath.Join(dataDir(), "remote-history.json"))
}
func (a *App) FavoriteRemote(id string, favorite bool) error {
	a.remoteMu.Lock()
	defer a.remoteMu.Unlock()
	return favoriteRemote(filepath.Join(dataDir(), "remote-history.json"), id, favorite)
}
func (a *App) CopyRemoteInvitation() error {
	state := a.RemoteStatus()
	if !state.Ready || !state.Running || state.ID == "" {
		return errors.New(state.Message)
	}
	return runtime.ClipboardSetText(a.ctx, "请在 XT盒子 → 远程协助 中输入设备 ID "+state.ID+"，选择申请授权连接，等待我确认。")
}

// Only the random reference crosses the UAC command line. DPAPI binds the
// temporary secret to the initiating Windows user.
func remotePasswordTask(task string, args []string, password string, timeout time.Duration) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	ref := hex.EncodeToString(nonce[:])
	dir := filepath.Join(boxRemoteDir(), "pending", ref)
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := remoteassist.SavePassword(dir, password); err != nil {
		return err
	}
	return runAdmin(task, append(args, ref), timeout)
}

func pendingRemotePassword(ref string) (string, error) {
	if len(ref) != 32 {
		return "", errors.New("无效的密码请求")
	}
	if _, err := hex.DecodeString(ref); err != nil {
		return "", errors.New("无效的密码请求")
	}
	password := remoteassist.LoadPassword(filepath.Join(boxRemoteDir(), "pending", ref))
	if password == "" {
		return "", errors.New("无法读取临时密码，请使用当前 Windows 账号批准此操作")
	}
	return password, nil
}

func boxRemoteAdmin(name string, args []string) error {
	switch name {
	case "xt-engine-enable", "xt-engine-disable":
		if len(args) != 0 {
			return errors.New("参数无效")
		}
		engine, err := installedXTEngine()
		if err != nil {
			return err
		}
		enable := name == "xt-engine-enable"
		if enable {
			_, _, err = remoteassist.XTServiceState(engine)
			if errors.Is(err, syscall.Errno(1060)) {
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, engine, "--install-service")
				cmd.Dir = filepath.Dir(engine)
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				if err = cmd.Run(); err != nil {
					return errors.New("XT 后台服务注册失败")
				}
			} else if err != nil {
				return err
			}
		}
		return remoteassist.SetXTBackground(engine, enable)
	case "box-remote-enable":
		if len(args) != 2 || !filepath.IsAbs(args[0]) || filepath.Base(args[0]) != remoteassist.ZipName {
			return errors.New("组件参数无效")
		}
		password, err := pendingRemotePassword(args[1])
		if err != nil {
			return err
		}
		if err := remoteassist.InstallManagedPackage(args[0]); err != nil {
			return err
		}
		if err := remoteassist.SetConsoleOnly(); err != nil {
			return err
		}
		if err := remoteassist.SetManagedBackground(true); err != nil {
			return err
		}
		if err := remoteassist.SetPassword(password); err != nil {
			return err
		}
		return remoteassist.RemoveManagedShortcuts()
	case "box-remote-disable":
		if len(args) != 0 {
			return errors.New("参数无效")
		}
		return remoteassist.SetManagedBackground(false)
	case "box-remote-password":
		if len(args) != 1 {
			return errors.New("参数无效")
		}
		password, err := pendingRemotePassword(args[0])
		if err != nil {
			return err
		}
		return remoteassist.SetPassword(password)
	}
	return errors.New("不支持的远程操作")
}

func (a *App) RemoteSourcePage() { runtime.BrowserOpenURL(a.ctx, remoteassist.SourceURL) }

// Keep diagnostics limited to fields intended for sharing.
func (a *App) CopyRemoteDiagnostics() error {
	s := a.RemoteStatus()
	report := struct {
		CheckedAt      string `json:"checked_at"`
		Component      string `json:"component"`
		Ready          bool   `json:"ready"`
		ServiceRunning bool   `json:"service_running"`
		Autostart      bool   `json:"autostart"`
		DeviceID       string `json:"device_id"`
		Registration   string `json:"registration"`
		Session        string `json:"session"`
	}{time.Now().UTC().Format(time.RFC3339), s.Version, s.Ready, s.Running, s.Background, s.ID, s.Registration, "not_observed"}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return runtime.ClipboardSetText(a.ctx, string(data))
}

type RemoteAccountDevice struct {
	Identity     string `json:"identity"`
	Registration string `json:"registration"`
	ID           string `json:"device_id"`
	Name         string `json:"name"`
}

func (a *App) RemoteAccountDevices() ([]RemoteAccountDevice, error) {
	token := a.getToken()
	if token == "" {
		return nil, errors.New("请先登录 XT 账号")
	}
	var result struct {
		Items []RemoteAccountDevice `json:"items"`
	}
	if err := call("GET", "/api/box/remote/devices", token, nil, &result); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(4, len(result.Items)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				item := &result.Items[i]
				item.Registration = "unknown"
				if item.Identity != "verified" || ctx.Err() != nil {
					continue
				}
				online, err := remoteassist.RegistrationOnline(ctx, "zero.kj1001.top:21115", item.ID)
				if err == nil {
					if online {
						item.Registration = "online"
					} else {
						item.Registration = "offline"
					}
				}
			}
		}()
	}
	for i := range result.Items {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	if a.getToken() != token {
		return nil, errors.New("账号已切换，请重新读取设备")
	}
	return result.Items, nil
}
