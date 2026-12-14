//go:build !windows

package guard

// EnsureAuditDirAccess 非 Windows 上只保证目录能建出来。
func EnsureAuditDirAccess(dir string) error {
	if dir == "" {
		return errNotWindows
	}
	return nil
}
