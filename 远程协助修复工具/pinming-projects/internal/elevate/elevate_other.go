//go:build !windows

package elevate

import (
	"errors"
	"time"
)

// IsElevated 非 Windows 恒为 false。
func IsElevated() bool { return false }

// Run 非 Windows 不支持提权。
func Run(task string, args []string, timeout time.Duration) (Result, error) {
	return Result{}, errors.New("提权任务仅支持 Windows")
}
