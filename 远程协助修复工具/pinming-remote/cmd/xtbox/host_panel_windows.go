//go:build windows

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
	"pinming-remote/internal/remoteassist"
)

var user32Host = windows.NewLazySystemDLL("user32.dll")
var hostPanel struct {
	sync.Mutex
	handle  uintptr
	process *os.Process
}

type hostMessage struct {
	HWND           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

func hostUTF16(s string) *uint16 { ptr, _ := windows.UTF16PtrFromString(s); return ptr }

func (a *App) HasHostedRemoteEngine() bool { return xtEngineSHA256 != "" }

// Bounds are physical client pixels supplied by the XT view.
func (a *App) OpenHostedRemote(id string, x, y, width, height int) error {
	return a.openHostedRemote(id, x, y, width, height, "", nil, "", false)
}

func (a *App) OpenHostedFiles(id string, x, y, width, height int) error {
	return a.openHostedRemote(id, x, y, width, height, "", nil, "", true)
}

// Set only for an engine digest tested with the account identity handshake.
var xtAccountEngineSHA256 string

func (a *App) HasAccountRemoteEngine() bool {
	return xtEngineSHA256 != "" && xtEngineSHA256 == xtAccountEngineSHA256
}

func (a *App) OpenAccountRemote(id string, password string, x, y, width, height int) error {
	return a.openAccountSession(id, password, x, y, width, height, false)
}

func (a *App) OpenAccountFiles(id string, password string, x, y, width, height int) error {
	return a.openAccountSession(id, password, x, y, width, height, true)
}

func (a *App) openAccountSession(id string, password string, x, y, width, height int, files bool) error {
	if !a.HasAccountRemoteEngine() {
		return errors.New("当前引擎尚不支持同账号连接")
	}
	token := a.getToken()
	if token == "" {
		return errors.New("请先登录 XT 账号")
	}
	var result struct {
		AccountID int64 `json:"account_id"`
		Items     []struct {
			ID       string `json:"device_id"`
			Identity string `json:"identity"`
			Key      string `json:"verified_device_key"`
		} `json:"items"`
	}
	if err := call("GET", "/api/box/remote/devices", token, nil, &result); err != nil {
		return err
	}
	if result.AccountID <= 0 || token != a.getToken() {
		return errors.New("账号状态已变更，请重新登录")
	}
	for _, device := range result.Items {
		if device.ID != id || device.Identity != "verified" {
			continue
		}
		key, err := base64.StdEncoding.DecodeString(device.Key)
		if err != nil || len(key) != 32 {
			return errors.New("设备身份无效")
		}
		scope := remoteassist.CredentialScope{AccountID: result.AccountID, DeviceKey: device.Key, AuthVersion: 1}
		if password == "" {
			password, err = remoteassist.RememberedPassword(filepath.Join(dataDir(), "remote-credentials"), scope)
			if err != nil {
				return errors.New("请输入目标电脑的安全密码")
			}
		}
		if len(password) < 8 || len(password) > 128 {
			return errors.New("安全密码长度无效")
		}
		return a.openHostedRemote(id, x, y, width, height, token, &scope, password, files)
	}
	return errors.New("设备不属于当前账号或需要重新验证")
}

func (a *App) openHostedRemote(id string, x, y, width, height int, token string, scope *remoteassist.CredentialScope, password string, files bool) error {
	peer, err := remoteassist.NormalizeID(id)
	if err != nil {
		return err
	}
	if !validHostBounds(x, y, width, height) {
		return errors.New("远程画面区域无效")
	}
	engine, err := installedXTEngine()
	if err != nil {
		return err
	}
	// The legacy service and webview may report a different ID after migration.
	idCtx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	query := exec.CommandContext(idCtx, engine, "--get-id")
	query.Dir = filepath.Dir(engine)
	query.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := query.Output()
	if err != nil {
		return errors.New("XT 引擎未能读取本机设备 ID")
	}
	localID, err := remoteassist.ParseDeviceIDOutput(string(raw))
	if err != nil {
		return errors.New("XT 引擎的本机设备 ID 尚未就绪")
	}
	if localID == peer {
		return errors.New("不能连接本机设备 ID")
	}
	hostPanel.Lock()
	defer hostPanel.Unlock()
	if hostPanel.handle != 0 {
		return errors.New("请先结束当前远程会话")
	}
	parent, _, _ := user32Host.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(hostUTF16("wailsWindow"))), uintptr(unsafe.Pointer(hostUTF16("XT盒子 v"+AppVersion))))
	var owner uint32
	if parent == 0 {
		return errors.New("未找到盒子窗口")
	}
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(parent), &owner); err != nil || owner != uint32(os.Getpid()) {
		return errors.New("盒子窗口身份不匹配")
	}
	type result struct {
		handle uintptr
		err    error
	}
	ready := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		panel, _, why := user32Host.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(hostUTF16("STATIC"))), 0, 0x56000000, uintptr(x), uintptr(y), uintptr(width), uintptr(height), parent, 0, 0, 0)
		if panel == 0 {
			ready <- result{err: why}
			return
		}
		ready <- result{handle: panel}
		var msg hostMessage
		for {
			n, _, _ := user32Host.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(n) <= 0 {
				break
			}
			user32Host.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
			user32Host.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
			alive, _, _ := user32Host.NewProc("IsWindow").Call(panel)
			if alive == 0 {
				break
			}
		}
	}()
	r := <-ready
	if r.err != nil {
		return r.err
	}
	mode := "--xt-hosted-desktop"
	if files {
		mode = "--xt-hosted-file"
	}
	cmd := exec.CommandContext(a.ctx, engine, mode, peer, strconv.FormatUint(uint64(r.handle), 10), strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(engine)
	var receipt *os.File
	var nonce string
	if scope != nil {
		if token != a.getToken() {
			user32Host.NewProc("PostMessageW").Call(r.handle, 0x10, 0, 0)
			return errors.New("账号已切换")
		}
		var challenge [32]byte
		if _, err = rand.Read(challenge[:]); err != nil {
			user32Host.NewProc("PostMessageW").Call(r.handle, 0x10, 0, 0)
			return err
		}
		nonce = hex.EncodeToString(challenge[:])
		var writer *os.File
		receipt, writer, err = os.Pipe()
		if err != nil {
			user32Host.NewProc("PostMessageW").Call(r.handle, 0x10, 0, 0)
			return err
		}
		defer writer.Close()
		cmd.Stdout = writer
		cmd.Stdin = strings.NewReader(password)
		cmd.Env = append(os.Environ(), "XT_REMOTE_EXPECTED_PEER_KEY="+scope.DeviceKey, "XT_REMOTE_PASSWORD_PIPE=1", "XT_REMOTE_AUTH_NONCE="+nonce)
	}
	if err = cmd.Start(); err != nil {
		if receipt != nil {
			receipt.Close()
		}
		user32Host.NewProc("PostMessageW").Call(r.handle, 0x10, 0, 0)
		return err
	}
	if receipt != nil {
		go func() {
			defer receipt.Close()
			scan := bufio.NewScanner(receipt)
			for scan.Scan() {
				line := scan.Text()
				success := line == "XT-AUTH-V1 "+nonce+" VERIFIED"
				rejected := line == "XT-AUTH-V1 "+nonce+" REJECTED"
				if !success && !rejected {
					continue
				}
				var cacheErr error
				a.mu.Lock()
				sameAccount := a.token == token
				if sameAccount {
					dir := filepath.Join(dataDir(), "remote-credentials")
					if success {
						cacheErr = remoteassist.RememberAuthenticatedPassword(dir, *scope, password)
					} else {
						cacheErr = remoteassist.ForgetRememberedPassword(dir, *scope)
					}
				}
				a.mu.Unlock()
				if cacheErr != nil {
					wailsruntime.EventsEmit(a.ctx, "box:remote-credential-error")
				} else if rejected && sameAccount {
					wailsruntime.EventsEmit(a.ctx, "box:remote-password-rejected")
				}
				break
			}
		}()
	}
	hostPanel.handle, hostPanel.process = r.handle, cmd.Process
	go func() {
		_ = cmd.Wait()
		hostPanel.Lock()
		defer hostPanel.Unlock()
		if hostPanel.process == cmd.Process {
			user32Host.NewProc("PostMessageW").Call(r.handle, 0x10, 0, 0)
			hostPanel.handle, hostPanel.process = 0, nil
			if a.ctx.Err() == nil {
				wailsruntime.EventsEmit(a.ctx, "box:hosted-remote-exit", cmd.Process.Pid)
			}
		}
	}()
	return nil
}

func (a *App) HostedRemoteRunning() bool {
	hostPanel.Lock()
	defer hostPanel.Unlock()
	return hostPanel.process != nil
}

func validHostBounds(x, y, w, h int) bool {
	return x >= 0 && y >= 0 && w > 0 && h > 0 && w <= 65535 && h <= 65535 && x <= 65535-w && y <= 65535-h
}

func (a *App) LayoutHostedRemote(x, y, w, h int, visible bool) {
	hostPanel.Lock()
	defer hostPanel.Unlock()
	panel := hostPanel.handle
	if panel == 0 {
		return
	}
	if !visible || !validHostBounds(x, y, w, h) {
		user32Host.NewProc("ShowWindowAsync").Call(panel, 0)
		return
	}
	// SWP_ASYNCWINDOWPOS avoids blocking the shell on a stalled viewer.
	user32Host.NewProc("SetWindowPos").Call(panel, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x4050)
	child, _, _ := user32Host.NewProc("GetWindow").Call(panel, 5)
	if child != 0 {
		user32Host.NewProc("SetWindowPos").Call(child, 0, 0, 0, uintptr(w), uintptr(h), 0x4014)
	}
}
func (a *App) CloseHostedRemote() {
	hostPanel.Lock()
	defer hostPanel.Unlock()
	if hostPanel.handle != 0 {
		user32Host.NewProc("PostMessageW").Call(hostPanel.handle, 0x10, 0, 0)
	}
}
