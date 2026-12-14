//go:build !windows

package update

import "fmt"

// RestartSelf 非 Windows 没有绿色版自替换后的界面重启。
func RestartSelf(exe string) error {
	_ = exe
	return fmt.Errorf("自动重启只在 Windows 上可用")
}
