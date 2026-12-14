//go:build !windows

package elevate

import (
	"errors"
	"time"
)

// IsElevated 非 Windows 平台恒为 false（本工具只在 Windows 上使用，
// 这个文件只为在 Linux 上跑通用逻辑的单元测试）。
func IsElevated() bool { return false }

// Run 非 Windows 平台不支持提权。
func Run(task string, args []string, timeout time.Duration) (Result, error) {
	return Result{}, errors.New("提权任务仅支持 Windows")
}

// Launch 非 Windows 平台不支持。
func Launch(file string, args []string) error { return errors.New("仅支持 Windows") }
