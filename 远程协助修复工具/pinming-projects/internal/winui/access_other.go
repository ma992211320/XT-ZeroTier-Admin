//go:build !windows

package winui

import (
	"errors"
	"io/fs"
	"os"
)

func isDeniedErrno(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, fs.ErrPermission)
}
