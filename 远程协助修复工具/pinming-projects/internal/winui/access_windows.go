//go:build windows

package winui

import (
	"errors"

	"golang.org/x/sys/windows"
)

func isDeniedErrno(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
