// Package winsys 封装两端共用的 Windows 系统查询：服务状态、ZeroTier CLI、
// 网卡 IP、网络类别、TCP 探测。全部只读。
package winsys

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/gbk"
)

// ServiceStatus 查询 Windows 服务状态，返回 .NET ServiceControllerStatus
// 风格的字符串（Running/Stopped/...）；服务不存在返回 ("", false)。
// 只申请 QUERY_STATUS 权限，非管理员也能查。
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
	case windows.SERVICE_PAUSED:
		return "Paused", true
	case windows.SERVICE_PAUSE_PENDING:
		return "PausePending", true
	case windows.SERVICE_CONTINUE_PENDING:
		return "ContinuePending", true
	}
	return "Unknown", true
}

// TestTCP 探测 TCP 端口是否可连。
func TestTCP(ip string, port string, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), timeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// RunHidden 执行外部命令且不闪黑窗，输出按 GBK 解码。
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
	}
	return strings.TrimSpace(gbk.Decode(out)), err
}

// ---------------------------------------------------------------------------
// ZeroTier
// ---------------------------------------------------------------------------

// FindZeroTierCli 定位 zerotier-cli（.bat 或 .exe）。
func FindZeroTierCli() string {
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")
	cands := []string{
		filepath.Join(pf, `ZeroTier\One\zerotier-cli.bat`),
		filepath.Join(pf, `ZeroTier\One\zerotier-cli.exe`),
		filepath.Join(pf86, `ZeroTier\One\zerotier-cli.bat`),
		filepath.Join(pf86, `ZeroTier\One\zerotier-cli.exe`),
	}
	for _, p := range cands {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("zerotier-cli"); err == nil {
		return p
	}
	return ""
}

// RunZeroTierCli 执行 zerotier-cli，找不到或失败返回空串。
// 普通权限读不到 authtoken.secret 时，改用提权时缓存的那份（-T）再试一次。
func RunZeroTierCli(args ...string) string {
	cli := FindZeroTierCli()
	if cli == "" {
		return ""
	}
	out := runCli(cli, args)
	if strings.Contains(out, "authtoken.secret") {
		if token := cachedZeroTierToken(); token != "" {
			out = runCli(cli, append([]string{"-T" + token}, args...))
		}
	}
	return out
}

func runCli(cli string, args []string) string {
	var out string
	if strings.HasSuffix(strings.ToLower(cli), ".bat") {
		out, _ = RunHidden(8*time.Second, "cmd", append([]string{"/c", cli}, args...)...)
	} else {
		out, _ = RunHidden(8*time.Second, cli, args...)
	}
	return out
}

// ZeroTier 的 authtoken.secret 只给管理员和 SYSTEM 读，客户端平时是普通权限，
// 读不到就查不出节点和网络状态（界面一直显示"未加入"）。提权运行时复制一份到当前用户目录。
func zeroTierTokenCache() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "XTZeroTier", "authtoken.secret")
	}
	return ""
}

func cachedZeroTierToken() string {
	p := zeroTierTokenCache()
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	token := strings.TrimSpace(string(b))
	for _, c := range token {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return ""
		}
	}
	return token
}

// SaveZeroTierToken 在管理员权限下把 ZeroTier 的 authtoken 缓存到当前用户目录，没装或读不到就跳过。
func SaveZeroTierToken() {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	b, err := os.ReadFile(filepath.Join(pd, `ZeroTier\One\authtoken.secret`))
	token := strings.TrimSpace(string(b))
	dst := zeroTierTokenCache()
	if err != nil || token == "" || dst == "" || cachedZeroTierToken() == token {
		return
	}
	_ = os.MkdirAll(filepath.Dir(dst), 0o700)
	_ = os.WriteFile(dst, []byte(token), 0o600)
}

// ZeroTierAdapterIPs 枚举 ZeroTier 虚拟网卡上的 IPv4（排除 169.* 链路本地）。
func ZeroTierAdapterIPs() []string {
	var ips []string
	for _, n := range zeroTierIPNets() {
		ips = append(ips, n.IP.String())
	}
	return ips
}

// ZeroTierAdapterNets 返回 ZeroTier 虚拟网卡所在的 IPv4 网段（如 192.168.42.0/24），
// Agent 用它做访问白名单和防火墙 remoteip。
func ZeroTierAdapterNets() []*net.IPNet {
	var nets []*net.IPNet
	seen := map[string]bool{}
	for _, n := range zeroTierIPNets() {
		nw := &net.IPNet{IP: n.IP.Mask(n.Mask), Mask: n.Mask}
		if !seen[nw.String()] {
			seen[nw.String()] = true
			nets = append(nets, nw)
		}
	}
	return nets
}

func zeroTierIPNets() []*net.IPNet {
	var out []*net.IPNet
	ifs, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifs {
		if !strings.Contains(strings.ToLower(ifc.Name), "zerotier") {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4[0] == 169 {
				continue
			}
			mask := ipn.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			out = append(out, &net.IPNet{IP: ip4, Mask: mask})
		}
	}
	return out
}

// ZeroTierNetworkCategory 查询 ZeroTier 网卡的网络类别（Private/Public/...）。
// 该信息只有 PowerShell 的 Get-NetConnectionProfile 暴露，做一次受限调用。
func ZeroTierNetworkCategory() string {
	out, _ := RunHidden(6*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		`(Get-NetConnectionProfile -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceAlias -match 'ZeroTier' } | Select-Object -First 1).NetworkCategory`)
	return strings.TrimSpace(out)
}
