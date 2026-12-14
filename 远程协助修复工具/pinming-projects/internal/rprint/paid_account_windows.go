//go:build windows

package rprint

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"pinming-projects/internal/winsys"
	"time"
	"unsafe"
)

func securePaidDir() error {
	if err := os.MkdirAll(DataDir(), 0700); err != nil {
		return err
	}
	// 按 SID 限制为本机管理员与 SYSTEM，避免本机其他普通账户读取计费令牌。
	if out, err := winsys.RunHidden(20*time.Second, "icacls.exe", DataDir(), "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"); err != nil {
		return fmt.Errorf("保护收费打印目录失败: %s", out)
	}
	return nil
}
func protectPaid(b []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_LOCAL_MACHINE|windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
func unprotectPaid(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, fmt.Errorf("空登录文件")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
