//go:build windows

package remoteassist

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SetPassword runs elevated: the installed build hands the permanent password
// to its service over IPC. The service may still be starting right after
// installation, so it is retried for a while.
func SetPassword(password string) error {
	if err := CheckPassword(password); err != nil {
		return err
	}
	if !ServiceInstalled() || !fileExists(installedExe()) {
		return errors.New("远程后台服务还没安装，无法设置连接密码")
	}
	startService()
	for i := 0; i < 15; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		c := exec.CommandContext(ctx, installedExe(), "--password", password)
		c.Dir = installedDir()
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		output, runErr := c.Output()
		cancel()
		if runErr == nil && strings.TrimSpace(string(output)) == "Done!" {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New("远程组件未确认密码设置成功，请检查后台服务后重试")
}

// SavePassword keeps the password for display in this user's assist window,
// encrypted with the user's Windows credentials (DPAPI).
func SavePassword(dir, password string) error {
	in := windows.DataBlob{Size: uint32(len(password)), Data: unsafe.StringData(password)}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, passwordFile), unsafe.Slice(out.Data, out.Size), 0600)
}

// LoadPassword returns the saved password, or "" if there is none.
func LoadPassword(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, passwordFile))
	if err != nil || len(b) == 0 {
		return ""
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
		return ""
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	p := string(unsafe.Slice(out.Data, out.Size))
	if CheckPassword(p) != nil {
		return ""
	}
	return p
}

func HasSavedPassword(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, passwordFile))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}
