//go:build !windows

package boxrelayclient

import (
	"context"
	"errors"
)

func Discover(context.Context) (map[string]Local, error) {
	return nil, errors.New("XTBox relay requires Windows")
}
func signLocal(Local, []byte) (string, error) { return "", errors.New("XTBox relay requires Windows") }
