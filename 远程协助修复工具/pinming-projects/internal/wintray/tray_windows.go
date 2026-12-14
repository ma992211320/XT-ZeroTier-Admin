//go:build windows

package wintray

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	nimAdd    = 0x00000000
	nimDelete = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	wmAppTray   = 0x8001
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmLDblClk   = 0x0203
	wmCommand   = 0x0111
	wmDestroy   = 0x0002

	menuOpen = 1
	menuQuit = 2

	mfString    = 0x0000
	tpmLeft     = 0x0000
	tpmBottom   = 0x0020
	tpmRightBtn = 0x0002
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             windows.HWND
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
}

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	HWnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type trayImpl struct {
	hwnd  windows.HWND
	icon  windows.Handle
	class *uint16
	loop  sync.WaitGroup
}

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procShellNotifyIcon      = shell32.NewProc("Shell_NotifyIconW")
	procExtractIconEx        = shell32.NewProc("ExtractIconExW")
	procCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	procAppendMenu           = user32.NewProc("AppendMenuW")
	procTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	procDestroyMenu          = user32.NewProc("DestroyMenu")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procCreateWindowEx       = user32.NewProc("CreateWindowExW")
	procRegisterClassEx      = user32.NewProc("RegisterClassExW")
	procDefWindowProc        = user32.NewProc("DefWindowProcW")
	procGetMessage           = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessage      = user32.NewProc("DispatchMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procPostMessage          = user32.NewProc("PostMessageW")
	procLoadIcon             = user32.NewProc("LoadIconW")
	procDestroyIcon          = user32.NewProc("DestroyIcon")
	procGetModuleHandle = kernel32.NewProc("GetModuleHandleW")

	trayWndProc = syscall.NewCallback(trayWndProcGo)

	aliveMu sync.Mutex
	alive   *Tray
)

func (t *Tray) start() error {
	aliveMu.Lock()
	if t.impl != nil && t.impl.hwnd != 0 {
		aliveMu.Unlock()
		return nil
	}
	if alive != nil && alive != t && alive.impl != nil && alive.impl.hwnd != 0 {
		aliveMu.Unlock()
		return nil
	}
	alive = t
	t.impl = &trayImpl{}
	aliveMu.Unlock()

	ready := make(chan error, 1)
	t.impl.loop.Add(1)
	go t.loop(ready)
	return <-ready
}

func (t *Tray) stop() {
	aliveMu.Lock()
	impl := t.impl
	aliveMu.Unlock()
	if impl == nil || impl.hwnd == 0 {
		return
	}
	_, _, _ = procPostMessage.Call(uintptr(impl.hwnd), wmDestroy, 0, 0)
	done := make(chan struct{})
	go func() {
		impl.loop.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		// 消息循环若没绑住 OS 线程，GetMessage 收不到 WM_DESTROY，
		// 不能让 shutdown 永远卡在这里。
	}
}

func (t *Tray) loop(ready chan error) {
	runtime.LockOSThread()
	defer t.impl.loop.Done()

	className, err := windows.UTF16PtrFromString("PinmingProjectsTray")
	if err != nil {
		ready <- err
		return
	}
	t.impl.class = className
	hinst, _, _ := procGetModuleHandle.Call(0)

	wc := wndClassEx{
		LpfnWndProc:   trayWndProc,
		HInstance:     windows.Handle(hinst),
		LpszClassName: className,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, last := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		if errno, ok := last.(syscall.Errno); !ok || errno != 1410 { // 类已注册
			ready <- fmt.Errorf("注册托盘窗口类失败: %v", last)
			return
		}
	}

	title, _ := windows.UTF16PtrFromString(t.Tip)
	hwnd, _, last := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0,
		^uintptr(2), // HWND_MESSAGE
		0,
		hinst,
		0,
	)
	if hwnd == 0 {
		ready <- fmt.Errorf("创建托盘窗口失败: %v", last)
		return
	}
	t.impl.hwnd = windows.HWND(hwnd)
	t.impl.icon = loadExeIcon()
	if err := t.notify(nimAdd); err != nil {
		ready <- err
		_, _, _ = procDestroyWindow.Call(hwnd)
		return
	}
	ready <- nil

	var m msg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		ret := int32(r)
		if ret == 0 || ret == -1 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (t *Tray) notify(action uint32) error {
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = t.impl.hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmAppTray
	nid.HIcon = t.impl.icon
	tip := t.Tip
	if tip == "" {
		tip = "XT项目管理"
	}
	u, err := windows.UTF16FromString(tip)
	if err != nil {
		return err
	}
	copy(nid.SzTip[:], u)
	r, _, last := procShellNotifyIcon.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
	if r == 0 {
		return fmt.Errorf("系统托盘失败: %v", last)
	}
	return nil
}

func (t *Tray) cleanup() {
	if t.impl == nil {
		return
	}
	if t.impl.hwnd != 0 {
		_ = t.notify(nimDelete)
		hwnd := t.impl.hwnd
		t.impl.hwnd = 0
		_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
	}
	if t.impl.icon != 0 {
		_, _, _ = procDestroyIcon.Call(uintptr(t.impl.icon))
		t.impl.icon = 0
	}
	aliveMu.Lock()
	if alive == t {
		alive = nil
	}
	aliveMu.Unlock()
}

func trayWndProcGo(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	aliveMu.Lock()
	t := alive
	aliveMu.Unlock()
	if t == nil {
		r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
		return r
	}
	switch msg {
	case wmAppTray:
		switch lParam {
		case wmLButtonUp, wmLDblClk:
			if t.OnShow != nil {
				go t.OnShow()
			}
		case wmRButtonUp:
			t.popupMenu(hwnd)
		}
		return 0
	case wmCommand:
		switch wParam & 0xffff {
		case menuOpen:
			if t.OnShow != nil {
				go t.OnShow()
			}
		case menuQuit:
			if t.OnQuit != nil {
				go t.OnQuit()
			}
		}
		return 0
	case wmDestroy:
		t.cleanup()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

func (t *Tray) popupMenu(hwnd windows.HWND) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	addMenu(menu, menuOpen, "打开")
	addMenu(menu, menuQuit, "退出")
	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(uintptr(hwnd))
	_, _, _ = procTrackPopupMenu.Call(menu, tpmLeft|tpmBottom|tpmRightBtn, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(hwnd), 0)
	_, _, _ = procPostMessage.Call(uintptr(hwnd), 0, 0, 0)
}

func addMenu(menu uintptr, id uint16, text string) {
	p, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _, _ = procAppendMenu.Call(menu, mfString, uintptr(id), uintptr(unsafe.Pointer(p)))
}

func loadExeIcon() windows.Handle {
	exe, err := os.Executable()
	if err == nil {
		p, err := windows.UTF16PtrFromString(exe)
		if err == nil {
			var large, small windows.Handle
			n, _, _ := procExtractIconEx.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&large)), uintptr(unsafe.Pointer(&small)), 1)
			if n > 0 {
				if small != 0 {
					if large != 0 && large != small {
						_, _, _ = procDestroyIcon.Call(uintptr(large))
					}
					return small
				}
				if large != 0 {
					return large
				}
			}
		}
	}
	ico, _, _ := procLoadIcon.Call(0, 32512) // IDI_APPLICATION
	return windows.Handle(ico)
}
