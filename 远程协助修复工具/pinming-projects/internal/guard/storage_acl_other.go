//go:build !windows

package guard

// RepairEmptyStorageACL 非 Windows 上没有 NTFS DACL，无需恢复。
func RepairEmptyStorageACL(string) ([]string, error) { return nil, nil }
