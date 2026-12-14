//go:build !windows

package scansync

import (
	"errors"
	"os"
	"syscall"
)

func publishNew(root *os.Root, temp, target string) error {
	// A hard link publishes without overwriting a name created while downloading.
	return root.Link(temp, target)
}

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

func validateLocalVolume(string) error {
	return nil
}
