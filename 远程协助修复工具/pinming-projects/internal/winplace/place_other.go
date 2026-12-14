//go:build !windows

package winplace

// ParkAll 非 Windows 上空操作。
func ParkAll(string) error { return nil }

// Sync 非 Windows 上空操作。
func Sync([]Place, int, string) error { return nil }

// RemoveOurs 非 Windows 上空操作。
func RemoveOurs() error { return nil }

// OpenThisPC 非 Windows 上不可用。
func OpenThisPC() error { return errUnsupported }

// EnsureWebClient 非 Windows 上空操作。
func EnsureWebClient() error { return nil }

// RaiseSizeLimit 非 Windows 上空操作。
func RaiseSizeLimit() error { return nil }

var errUnsupported = errNotWin{}

type errNotWin struct{}

func (errNotWin) Error() string { return "该功能仅在 Windows 上可用" }
