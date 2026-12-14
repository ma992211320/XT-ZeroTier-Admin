//go:build windows

package windrag

import (
	"context"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOleInitialize               = ole32.NewProc("OleInitialize")
	procOleUninitialize             = ole32.NewProc("OleUninitialize")
	procDoDragDrop                  = ole32.NewProc("DoDragDrop")
	procRegisterClipboardFormatW    = user32.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc                 = kernel32.NewProc("GlobalAlloc")
	procGlobalLock                  = kernel32.NewProc("GlobalLock")
	procGlobalUnlock                = kernel32.NewProc("GlobalUnlock")
	procGlobalFree                  = kernel32.NewProc("GlobalFree")
	procPeekMessage                 = user32.NewProc("PeekMessageW")
	procTranslateMessage            = user32.NewProc("TranslateMessage")
	procDispatchMessage             = user32.NewProc("DispatchMessageW")
	procMsgWaitForMultipleObjectsEx = user32.NewProc("MsgWaitForMultipleObjectsEx")
	procGetAsyncKeyState            = user32.NewProc("GetAsyncKeyState")
)

const (
	sOK            = 0
	sFalse         = 1
	eNointerface   = 0x80004002
	eNotimpl       = 0x80004001
	eInvalidarg    = 0x80070057
	eFail          = 0x80004005
	eAbort         = 0x80004004
	dvEFormatetc   = 0x80040064
	dvETymed       = 0x80040069
	dvELindex      = 0x80040068
	oleEAdvise     = 0x80040003
	dataSSameFmt   = 0x00040130
	dragDropDrop   = 0x00040100
	dragDropCancel = 0x00040101
	dragDropCursor = 0x00040102

	tymedHGlobal    = 1
	tymedIStream    = 4
	dvaspectContent = 1
	datadirGet      = 1
	dropEffectCopy  = 1
	mkLButton       = 0x0001
	ghnd            = 0x0042
	stgtyStream     = 2
	statflagNoname  = 1
	streamSeekSet   = 0
	streamSeekCur   = 1
	streamSeekEnd   = 2
	qsAllInput      = 0x04FF
	mwmoInputAvail  = 0x0004
	pmRemove        = 0x0001
	vkLButton       = 0x01
	instantDropMax  = 200 * time.Millisecond
)

var (
	iidIUnknown = windows.GUID{
		Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIDataObject = windows.GUID{
		Data1: 0x0000010e, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIDropSource = windows.GUID{
		Data1: 0x00000121, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIEnumFORMATETC = windows.GUID{
		Data1: 0x00000103, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIStream = windows.GUID{
		Data1: 0x0000000c, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidISequentialStream = windows.GUID{
		Data1: 0x0c733a30, Data2: 0x2a1c, Data3: 0x11ce,
		Data4: [8]byte{0xad, 0xe5, 0x00, 0xaa, 0x00, 0x44, 0x77, 0x3d},
	}
	iidIAsyncCap = windows.GUID{
		Data1: 0x3d8b0590, Data2: 0xf691, Data3: 0x11d2,
		Data4: [8]byte{0x8e, 0xa9, 0x00, 0x60, 0x97, 0xdf, 0x5b, 0xd4},
	}
)

var (
	cfFileGroupDesc uint16
	cfFileContents  uint16
)

func init() {
	cfFileGroupDesc = registerCF("FileGroupDescriptorW")
	cfFileContents = registerCF("FileContents")
	initVtables()
}

func registerCF(name string) uint16 {
	p, _ := windows.UTF16PtrFromString(name)
	r, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	return uint16(r)
}

func guidEq(a, b *windows.GUID) bool {
	return a != nil && b != nil && *a == *b
}

// Drag 启动 OLE 拖放。Explorer 落盘时才按需下载，大文件不用按住鼠标空等。
func Drag(ctx context.Context, req Request) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Open == nil {
		return fmt.Errorf("缺少下载方法")
	}
	if len(req.Items) == 0 {
		return fmt.Errorf("没有可拖出的文件")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procOleInitialize.Call(0)
	if hr != 0 && hr != 1 && hr != 0x80010106 {
		return fmt.Errorf("初始化拖放失败")
	}
	needUninit := hr != 0x80010106

	do := newDataObject(ctx, req)
	ds := newDropSource()

	if !leftButtonDown() {
		ds.release()
		do.release()
		do.waitGone(3 * time.Second)
		if needUninit {
			procOleUninitialize.Call()
		}
		return fmt.Errorf("请按住左键把文件拖到桌面或文件夹")
	}

	var effect uint32
	started := time.Now()
	hr, _, _ = procDoDragDrop.Call(
		uintptr(unsafe.Pointer(do)),
		uintptr(unsafe.Pointer(ds)),
		uintptr(dropEffectCopy),
		uintptr(unsafe.Pointer(&effect)),
	)
	elapsed := time.Since(started)
	runtime.KeepAlive(do)
	runtime.KeepAlive(ds)

	canceled := hr == dragDropCancel
	instantFail := hr == dragDropDrop && effect == 0 && elapsed < instantDropMax
	failed := (hr != 0 && hr != dragDropDrop && !canceled) || instantFail
	if !canceled && !failed && countFiles(req.Items) > 0 {
		do.waitCopy(ctx)
	}
	ds.release()
	do.release()
	do.waitGone(3 * time.Second)
	if needUninit {
		procOleUninitialize.Call()
	}
	if instantFail {
		return fmt.Errorf("没有拖到可接收的位置，可改用下载按钮")
	}
	if failed {
		return fmt.Errorf("没有拖到可接收的位置")
	}
	return nil
}

func leftButtonDown() bool {
	r, _, _ := procGetAsyncKeyState.Call(vkLButton)
	return r&0x8000 != 0
}

func allocHGlobal(b []byte) (uintptr, uintptr) {
	h, _, _ := procGlobalAlloc.Call(ghnd, uintptr(len(b)))
	if h == 0 {
		return 0, eFail
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return 0, eFail
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(p)), len(b))
	copy(dst, b)
	procGlobalUnlock.Call(h)
	return h, sOK
}

func pumpMessages() {
	var m [64]byte
	for {
		r, _, _ := procPeekMessage.Call(uintptr(unsafe.Pointer(&m[0])), 0, 0, 0, pmRemove)
		if r == 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m[0])))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m[0])))
	}
}

func (d *dataObject) waitCopy(ctx context.Context) {
	deadline := time.Now().Add(20 * time.Second)
	for {
		if d.copyDone.Load() {
			return
		}
		select {
		case <-ctx.Done():
			return
		default:
		}
		refs := atomic.LoadInt32(&d.refs)
		if d.hadContent.Load() && d.pending.Load() == 0 && refs <= 1 {
			return
		}
		if !d.hadContent.Load() && time.Now().After(deadline) {
			return
		}
		procMsgWaitForMultipleObjectsEx.Call(0, 0, 50, qsAllInput, mwmoInputAvail)
		pumpMessages()
	}
}

func (d *dataObject) waitGone(max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&d.refs) <= 0 && !liveHas(uintptr(unsafe.Pointer(d))) {
			return
		}
		procMsgWaitForMultipleObjectsEx.Call(0, 0, 30, qsAllInput, mwmoInputAvail)
		pumpMessages()
	}
}
