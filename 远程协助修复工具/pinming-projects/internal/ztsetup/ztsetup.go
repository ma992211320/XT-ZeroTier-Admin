// Package ztsetup 储存端服务侧安装 / 等待 ZeroTier（以 SYSTEM 运行，不再提权）。
package ztsetup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"pinming-projects/internal/winsys"
)

// ServiceName ZeroTier 的 Windows 服务名。
const ServiceName = "ZeroTierOneService"

// DefaultPanelBase 官方面板。
const DefaultPanelBase = "https://zero.kj1001.top"

// AllowedPanelBase 安装包下载源必须是 https，且属于白名单（官方或本机已保存的面板地址）。
func AllowedPanelBase(base, configured string) bool {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !strings.HasPrefix(strings.ToLower(base), "https://") {
		return false
	}
	allow := []string{DefaultPanelBase}
	cfg := strings.TrimRight(strings.TrimSpace(configured), "/")
	if strings.HasPrefix(strings.ToLower(cfg), "https://") {
		allow = append(allow, cfg)
	}
	for _, a := range allow {
		if strings.EqualFold(base, a) {
			return true
		}
	}
	return false
}

// IsNWID 16 位小写十六进制。
func IsNWID(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// MsiexecOK 0 成功；3010/1641 装好了但要求重启，ZeroTier 服务已能起来。
func MsiexecOK(code int) bool {
	return code == 0 || code == 3010 || code == 1641
}

// ParseAddress 从 zerotier-cli info 输出取出 10 位节点地址。
func ParseAddress(infoOut string) string {
	for _, line := range strings.Split(infoOut, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		for i := 0; i < len(f)-1; i++ {
			if f[i] == "info" && len(f[i+1]) == 10 {
				return strings.ToLower(f[i+1])
			}
		}
	}
	return ""
}

// WaitService 等 ZeroTier 服务进入 Running。
func WaitService(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if st, ok := winsys.ServiceStatus(ServiceName); ok && st == "Running" {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("ZeroTier 服务未能在预期时间内启动，请重启电脑后再试")
		}
		time.Sleep(2 * time.Second)
	}
}

// InstallMSI 静默安装已下载的 MSI，不等待 join。
func InstallMSI(msi string) error {
	if _, err := os.Stat(msi); err != nil {
		return fmt.Errorf("安装包不存在: %s", msi)
	}
	out, err := winsys.RunHidden(6*time.Minute, "msiexec", "/i", msi, "/qn", "/norestart")
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		return fmt.Errorf("静默安装失败: %w", err)
	}
	if !MsiexecOK(code) {
		detail := firstLine(out)
		if detail != "" {
			return fmt.Errorf("静默安装失败（msiexec 退出码 %d）: %s", code, detail)
		}
		return fmt.Errorf("静默安装失败（msiexec 退出码 %d）", code)
	}
	if err := WaitService(90 * time.Second); err != nil {
		return err
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
