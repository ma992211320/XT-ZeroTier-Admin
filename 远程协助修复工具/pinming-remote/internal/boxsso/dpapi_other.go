//go:build !windows

package boxsso

// 非 Windows 只给单测用：明文存取。
func protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }
