//go:build !windows

package winsys

import (
	"errors"
	"os/exec"
	"strings"
	"time"
)

// 非 Windows 平台的空实现：让纯逻辑包能在开发机/CI 上跑测试。
// 这些函数在生产（Windows）上不会被编译进去。

var errNotWindows = errors.New("该功能仅在 Windows 上可用")

// RunHidden 非 Windows 上就是普通执行。
func RunHidden(timeout time.Duration, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return "", errors.New("命令超时: " + name)
	}
	return strings.TrimSpace(string(out)), err
}

// OpenInExplorer 非 Windows 上不可用。
func OpenInExplorer(string) error { return errNotWindows }

// OpenFile 非 Windows 上不可用。
func OpenFile(string) error { return errNotWindows }

// RevealFile 非 Windows 上不可用。
func RevealFile(string) error { return errNotWindows }

// RunPowerShell 非 Windows 上不可用。
func RunPowerShell(time.Duration, string) (string, error) { return "", errNotWindows }

// IsAdmin 非 Windows 上恒为 false。
func IsAdmin() bool { return false }

// ServiceStatus 非 Windows 上恒为不存在。
func ServiceStatus(string) (string, bool) { return "", false }

// IEProxyAuto 非 Windows 上恒为关闭。
func IEProxyAuto() (autoDetect bool, autoConfigURL string) { return false, "" }

// DiskUsage 非 Windows 上返回 0。
func DiskUsage(string) (free, total int64, err error) { return 0, 0, errNotWindows }

// ZeroTierNetworkCategory 非 Windows 上返回空。
func ZeroTierNetworkCategory() string { return "" }

// SetZeroTierPrivate 非 Windows 上不可用。
func SetZeroTierPrivate() error { return errNotWindows }

// EnsureFirewallRule 非 Windows 上不可用。
func EnsureFirewallRule(string, int, string, string) error { return errNotWindows }

// RemoveFirewallRule 非 Windows 上不可用。
func RemoveFirewallRule(string) error { return errNotWindows }

// FirewallRuleExists 非 Windows 上恒为 false。
func FirewallRuleExists(string) bool { return false }
