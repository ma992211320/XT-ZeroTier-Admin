//go:build !windows

package access

import "errors"

func Protect([]byte) ([]byte, error) { return nil, errors.New("仅 Windows 支持保存登录凭据") }
func Unprotect([]byte) ([]byte, error) {
	return nil, errors.New("仅 Windows 支持读取登录凭据")
}
