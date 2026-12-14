//go:build unix

package store

import (
	"fmt"
	"os"
	"syscall"
)

func scanSyncDirIdentity(dir *os.File) (string, error) {
	info, err := dir.Stat()
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", ErrScanPath
	}
	return fmt.Sprintf("%x:%x", stat.Dev, stat.Ino), nil
}
