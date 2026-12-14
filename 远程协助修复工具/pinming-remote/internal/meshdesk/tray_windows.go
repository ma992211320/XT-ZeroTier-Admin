//go:build windows

package meshdesk

import (
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A separate hidden top-level window owns the icon and receives Explorer's
// TaskbarCreated broadcast. It never intercepts Wails' own window procedure.
var (
	trayUser32           = windows.NewLazySystemDLL("user32.dll")
	trayShell32          = windows.NewLazySystemDLL("shell32.dll")
	trayRegisterClass    = trayUser32.NewProc("RegisterClassExW")
	trayUnregisterClass  = trayUser32.NewProc("UnregisterClassW")
	trayCreateWindow     = trayUser32.NewProc("CreateWindowExW")
	trayDestroyWindow    = trayUser32.NewProc("DestroyWindow")
	trayDefaultProc      = trayUser32.NewProc("DefWindowProcW")
	trayGetMessage       = trayUser32.NewProc("GetMessageW")
	trayTranslateMessage = trayUser32.NewProc("TranslateMessage")
	trayDispatchMessage  = trayUser32.NewProc("DispatchMessageW")
	trayPostMessage      = trayUser32.NewProc("PostMessageW")
	trayPostQuit         = trayUser32.NewProc("PostQuitMessage")
	trayRegisterMessage  = trayUser32.NewProc("RegisterWindowMessageW")
	trayLoadIcon         = trayUser32.NewProc("LoadIconW")
	trayNotify           = trayShell32.NewProc("Shell_NotifyIconW")
	trayCreateMenu       = trayUser32.NewProc("CreatePopupMenu")
	trayAppendMenu       = trayUser32.NewProc("AppendMenuW")
	trayTrackMenu        = trayUser32.NewProc("TrackPopupMenu")
	trayDestroyMenu      = trayUser32.NewProc("DestroyMenu")
	traySetForeground    = trayUser32.NewProc("SetForegroundWindow")
	trayGetCursor        = trayUser32.NewProc("GetCursorPos")
)

const trayCallback = 0x8001 // WM_APP + 1

type trayPoint struct{ X, Y int32 }

type trayMessage struct {
	Window  uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Point   trayPoint
	Private uint32
}

type trayWindowClass struct {
	Size       uint32
	Style      uint32
	Procedure  uintptr
	ClassExtra int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	SmallIcon  uintptr
}

type trayNotifyData struct {
	Size            uint32
	Window          uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     uintptr
}

type trayIcon struct {
	window uintptr // Written before newTrayIcon returns; immutable afterwards.
	ready  atomic.Bool
	once   sync.Once
	done   chan struct{}
	show   func()
	exit   func()
}

func newTrayIcon(show, exit func()) *trayIcon {
	t := &trayIcon{done: make(chan struct{}), show: show, exit: exit}
	started := make(chan struct{})
	go t.run(started)
	<-started
	return t
}

func (t *trayIcon) available() bool { return t.ready.Load() }

func (t *trayIcon) close() {
	t.once.Do(func() {
		t.ready.Store(false)
		if t.window != 0 {
			trayPostMessage.Call(t.window, 0x0010, 0, 0) // WM_CLOSE
		}
	})
	<-t.done
}

func (t *trayIcon) run(started chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)
	defer t.ready.Store(false)

	var instance windows.Handle
	err := windows.GetModuleHandleEx(2, nil, &instance) // UNCHANGED_REFCOUNT
	if err != nil {
		close(started)
		return
	}
	className := windows.StringToUTF16Ptr("XTMeshHelperNotificationWindow")
	taskbarName := windows.StringToUTF16Ptr("TaskbarCreated")
	taskbarCreated, _, _ := trayRegisterMessage.Call(uintptr(unsafe.Pointer(taskbarName)))
	icon, _, _ := trayLoadIcon.Call(uintptr(instance), 3) // Existing RT_GROUP_ICON #3.
	if icon == 0 {
		icon, _, _ = trayLoadIcon.Call(0, 32512) // Shared system application icon.
	}
	data := trayNotifyData{ID: 1, Flags: 0x7, CallbackMessage: trayCallback, Icon: icon}
	data.Size = uint32(unsafe.Sizeof(data))
	copy(data.Tip[:], windows.StringToUTF16("XT组网助手 — 点击打开，右键显示菜单"))
	add := func() {
		data.Version = 0
		ok, _, _ := trayNotify.Call(0, uintptr(unsafe.Pointer(&data))) // NIM_ADD
		t.ready.Store(ok != 0)
		if ok != 0 {
			data.Version = 4                                   // NOTIFYICON_VERSION_4: keyboard and mouse activation.
			trayNotify.Call(4, uintptr(unsafe.Pointer(&data))) // NIM_SETVERSION
		}
	}
	callback := windows.NewCallback(func(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
		switch {
		case message == uint32(taskbarCreated) && taskbarCreated != 0:
			add()
			return 0
		case message == trayCallback:
			switch uint32(lparam) & 0xffff {
			case 0x0202, 0x0203, 0x0400, 0x0401: // Click, double-click, NIN_SELECT/KEYSELECT.
				go t.show()
			case 0x0205, 0x007b: // WM_RBUTTONUP / WM_CONTEXTMENU.
				t.menu(hwnd)
			}
			return 0
		case message == 0x0010: // WM_CLOSE
			t.ready.Store(false)
			trayPostQuit.Call(0)
			return 0
		case message == 0x0002: // WM_DESTROY
			trayPostQuit.Call(0)
			return 0
		}
		result, _, _ := trayDefaultProc.Call(hwnd, uintptr(message), wparam, lparam)
		return result
	})
	class := trayWindowClass{Procedure: callback, Instance: uintptr(instance), ClassName: className}
	class.Size = uint32(unsafe.Sizeof(class))
	atom, _, _ := trayRegisterClass.Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		close(started)
		return
	}
	defer trayUnregisterClass.Call(uintptr(unsafe.Pointer(className)), uintptr(instance))
	hwnd, _, _ := trayCreateWindow.Call(0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		close(started)
		return
	}
	defer trayDestroyWindow.Call(hwnd)
	t.window = hwnd
	data.Window = hwnd
	add()
	close(started)
	defer trayNotify.Call(2, uintptr(unsafe.Pointer(&data))) // NIM_DELETE on every exit path.
	var message trayMessage
	for {
		result, _, _ := trayGetMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		trayTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		trayDispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
	}
	runtime.KeepAlive(callback)
}

func (t *trayIcon) menu(hwnd uintptr) {
	menu, _, _ := trayCreateMenu.Call()
	if menu == 0 {
		return
	}
	defer trayDestroyMenu.Call(menu)
	openText := windows.StringToUTF16Ptr("打开 XT组网助手")
	exitText := windows.StringToUTF16Ptr("退出界面（保持后台组网）")
	trayAppendMenu.Call(menu, 0, 1, uintptr(unsafe.Pointer(openText)))
	trayAppendMenu.Call(menu, 0x800, 0, 0) // MF_SEPARATOR
	trayAppendMenu.Call(menu, 0, 2, uintptr(unsafe.Pointer(exitText)))
	var point trayPoint
	trayGetCursor.Call(uintptr(unsafe.Pointer(&point)))
	traySetForeground.Call(hwnd)
	command, _, _ := trayTrackMenu.Call(menu, 0x182, uintptr(point.X), uintptr(point.Y), 0, hwnd, 0)
	trayPostMessage.Call(hwnd, 0, 0, 0) // WM_NULL lets Explorer dismiss the popup correctly.
	switch command {
	case 1:
		go t.show()
	case 2:
		go t.exit()
	}
}
