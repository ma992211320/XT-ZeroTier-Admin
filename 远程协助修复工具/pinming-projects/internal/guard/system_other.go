//go:build !windows

package guard

import "errors"

var errNotWindows = errors.New("该功能仅在 Windows 上可用")

// LockDownSystemDir 非 Windows 上不可用。
func LockDownSystemDir(string) error { return errNotWindows }

// SystemDirLocked 非 Windows 上恒为 false。
func SystemDirLocked(string) bool { return false }

// EnableCFA 非 Windows 上不可用。
func EnableCFA(string, string) error { return errNotWindows }

// DisableCFA 非 Windows 上不可用。
func DisableCFA(string, string) error { return errNotWindows }

// CFAStatus 非 Windows 上恒为不适用。
func CFAStatus(string) string { return "不适用（非 Windows）" }

// ScanFile 非 Windows 上不做扫描，一律放行。
func ScanFile(string) (bool, string) { return true, "非 Windows，未扫描" }
