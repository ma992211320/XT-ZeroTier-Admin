//go:build windows

package rprint

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetPrinter = winspool.NewProc("GetPrinterW")
	procSetPrinter = winspool.NewProc("SetPrinterW")
)

const (
	printerAttributeShared = 0x8
	printerAllAccess       = 0x000F000C
)

type printerDefaults struct {
	Datatype      *uint16
	DevMode       uintptr
	DesiredAccess uint32
}

// DisableWindowsShare 关掉这台打印机的 Windows 共享（SMB）。没开共享时什么都不做，返回 false。
// 按 GetPrinter/SetPrinter 第 2 级读改写，只动 Attributes 里的共享位。
func DisableWindowsShare(name string) (bool, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false, err
	}
	def := printerDefaults{DesiredAccess: printerAllAccess}
	var h windows.Handle
	r, _, e := procOpenPrinter.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&def)))
	if r == 0 {
		return false, fmt.Errorf("打开打印机失败: %v", e)
	}
	defer procClosePrinter.Call(uintptr(h))

	var need uint32
	procGetPrinter.Call(uintptr(h), 2, 0, 0, uintptr(unsafe.Pointer(&need)))
	if need == 0 {
		return false, fmt.Errorf("读取打印机属性失败")
	}
	buf := make([]byte, need)
	r, _, e = procGetPrinter.Call(uintptr(h), 2, uintptr(unsafe.Pointer(&buf[0])), uintptr(need), uintptr(unsafe.Pointer(&need)))
	if r == 0 {
		return false, fmt.Errorf("读取打印机属性失败: %v", e)
	}
	pi := (*printerInfo2)(unsafe.Pointer(&buf[0]))
	if pi.Attributes&printerAttributeShared == 0 {
		return false, nil
	}
	pi.Attributes &^= printerAttributeShared
	// 共享描述符不用改，传 0 表示保留原安全设置
	pi.SecurityDesc = 0
	r, _, e = procSetPrinter.Call(uintptr(h), 2, uintptr(unsafe.Pointer(&buf[0])), 0)
	if r == 0 {
		return false, fmt.Errorf("关闭 Windows 共享失败: %v", e)
	}
	return true, nil
}
