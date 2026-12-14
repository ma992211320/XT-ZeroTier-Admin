//go:build windows

package winsys

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"pinming-projects/internal/gbk"
)

// RunHidden 执行外部命令且不闪黑窗，输出按 GBK 解码（中文 Windows 的
// netsh / icacls / powershell 输出都是 ANSI）。
func RunHidden(timeout time.Duration, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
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
		return "", fmt.Errorf("命令超时: %s", name)
	}
	return strings.TrimSpace(gbk.Decode(out)), err
}

// OpenInExplorer 在资源管理器里打开目录。不能走 RunHidden：隐藏窗口且超时杀进程，
// 文件夹窗口要么不出现，要么闪一下被关掉。
func OpenInExplorer(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("目录为空")
	}
	verb, err := windows.UTF16PtrFromString("explore")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("打开资源管理器失败: %w", err)
	}
	return nil
}

// OpenFile 用系统默认程序打开文件。
func OpenFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("无法用默认程序打开: %w", err)
	}
	return nil
}

// RevealFile 在资源管理器中选中该文件。
// 不用 exec.Command：路径含空格/中文时 Go 会再包一层引号，Explorer 直接忽略。
func RevealFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	path = filepath.Clean(path)
	file, err := windows.UTF16PtrFromString("explorer.exe")
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(`/select,"` + path + `"`)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, nil, file, params, nil, windows.SW_SHOWNORMAL); err != nil {
		if ferr := OpenInExplorer(filepath.Dir(path)); ferr != nil {
			return fmt.Errorf("打开文件位置失败: %w", err)
		}
	}
	return nil
}

// RunPowerShell 跑一段 PowerShell，返回 trim 后的输出。
func RunPowerShell(timeout time.Duration, script string) (string, error) {
	return RunHidden(timeout, "powershell", "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass", "-Command", script)
}

// IsAdmin 当前进程是否已提权。未提权的管理员账户这里是 false
// （UAC 过滤令牌改不了 ProgramData ACL、也装不了服务）。
func IsAdmin() bool {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &tok); err != nil {
		return false
	}
	defer tok.Close()
	return tok.IsElevated()
}

// ServiceStatus 查询 Windows 服务状态（Running/Stopped/...）。
func ServiceStatus(name string) (string, bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "", false
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	s, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return "", false
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(s, &st); err != nil {
		return "", false
	}
	switch st.CurrentState {
	case windows.SERVICE_RUNNING:
		return "Running", true
	case windows.SERVICE_STOPPED:
		return "Stopped", true
	case windows.SERVICE_START_PENDING:
		return "StartPending", true
	case windows.SERVICE_STOP_PENDING:
		return "StopPending", true
	}
	return "Unknown", true
}

// DiskUsage 返回指定路径所在卷的可用/总字节数。
func DiskUsage(path string) (free, total int64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var freeToCaller, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeToCaller, &totalBytes, &totalFree); err != nil {
		return 0, 0, err
	}
	return int64(freeToCaller), int64(totalBytes), nil
}

// ZeroTierNetworkCategory 查询 ZeroTier 网卡的网络类别（Private/Public）。
// 不是 Private 时 Windows 会收紧入站规则，需要提示用户。
func ZeroTierNetworkCategory() string {
	out, _ := RunPowerShell(8*time.Second,
		`(Get-NetConnectionProfile -ErrorAction SilentlyContinue | `+
			`Where-Object { $_.InterfaceAlias -match 'ZeroTier' } | Select-Object -First 1).NetworkCategory`)
	return strings.TrimSpace(out)
}

// SetZeroTierPrivate 把 ZeroTier 网卡的网络类别设为专用。
func SetZeroTierPrivate() error {
	_, err := RunPowerShell(15*time.Second,
		`Get-NetConnectionProfile -ErrorAction SilentlyContinue | `+
			`Where-Object { $_.InterfaceAlias -match 'ZeroTier' } | `+
			`Set-NetConnectionProfile -NetworkCategory Private -ErrorAction Stop`)
	return err
}

// ---------------------------------------------------------------------------
// 防火墙
// ---------------------------------------------------------------------------

// EnsureFirewallRule 放行某端口，来源限定在 remoteCIDR（如 192.168.42.0/24）。
// 已存在同名规则时先删再建，保证参数是最新的（换了 ZeroTier 网段也能跟上）。
func EnsureFirewallRule(ruleName string, port int, protocol, remoteCIDR string) error {
	_ = RemoveFirewallRule(ruleName)
	args := []string{
		"advfirewall", "firewall", "add", "rule",
		"name=" + ruleName, "dir=in", "action=allow",
		"protocol=" + protocol,
		fmt.Sprintf("localport=%d", port),
		"profile=any",
	}
	// 不限定来源等于把服务暴露给所有网络，这里必须给出网段
	if remoteCIDR != "" {
		args = append(args, "remoteip="+remoteCIDR)
	}
	out, err := RunHidden(15*time.Second, "netsh", args...)
	if err != nil {
		return fmt.Errorf("添加防火墙规则失败: %v (%s)", err, out)
	}
	return nil
}

// RemoveFirewallRule 删除同名规则（不存在时不算错）。
func RemoveFirewallRule(ruleName string) error {
	_, err := RunHidden(15*time.Second, "netsh", "advfirewall", "firewall",
		"delete", "rule", "name="+ruleName)
	return err
}

// FirewallRuleExists 同名规则是否存在。
func FirewallRuleExists(ruleName string) bool {
	out, _ := RunHidden(10*time.Second, "netsh", "advfirewall", "firewall",
		"show", "rule", "name="+ruleName)
	return strings.Contains(out, ruleName)
}

// IEProxyAuto 读 Internet 选项里的自动检测 / 自动配置脚本。
// WebClient 走这套设置，「自动检测」开着时连本机 WebDAV 也会卡很久。
func IEProxyAuto() (autoDetect bool, autoConfigURL string) {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return false, ""
	}
	defer k.Close()
	autoConfigURL, _, _ = k.GetStringValue("AutoConfigURL")
	autoConfigURL = strings.TrimSpace(autoConfigURL)

	ck, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings\Connections`, registry.QUERY_VALUE)
	if err != nil {
		return false, autoConfigURL
	}
	defer ck.Close()
	raw, _, err := ck.GetBinaryValue("DefaultConnectionSettings")
	if err != nil || len(raw) < 9 {
		return false, autoConfigURL
	}
	// 第 8 字节 bit3 = PROXY_TYPE_AUTO_DETECT
	autoDetect = raw[8]&0x08 != 0
	return autoDetect, autoConfigURL
}
