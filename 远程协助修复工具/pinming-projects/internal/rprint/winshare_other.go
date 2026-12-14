//go:build !windows

package rprint

// DisableWindowsShare 非 Windows 没有系统打印共享。
func DisableWindowsShare(name string) (bool, error) { return false, nil }
