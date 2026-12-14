// Package winsys 封装两端共用的系统查询：ZeroTier、网卡、磁盘、防火墙、服务。
//
// Windows 专有的部分放在 winsys_windows.go，其他平台有对应的空实现，
// 这样纯逻辑包在 Linux 上也能跑测试。
package winsys

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// TestTCP 探测 TCP 端口是否可连。
func TestTCP(ip, port string, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), timeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// Hostname 机器名，取不到时回落固定串，避免界面出现空白。
func Hostname() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "未知主机"
}

// CurrentUser 当前登录用户名。
func CurrentUser() string {
	for _, k := range []string{"USERNAME", "USER"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "未知用户"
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
	if runtime.GOOS == "darwin" {
		// launchd 起的服务 PATH 里没有 /usr/local/bin
		cands = []string{"/usr/local/bin/zerotier-cli", "/Library/Application Support/ZeroTier/One/zerotier-cli"}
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
func RunZeroTierCli(args ...string) string {
	cli := FindZeroTierCli()
	if cli == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(cli), ".bat") {
		out, _ := RunHidden(10*time.Second, "cmd", append([]string{"/c", cli}, args...)...)
		return out
	}
	out, _ := RunHidden(10*time.Second, cli, args...)
	return out
}

// ZeroTierInstalled ZeroTier 是否已安装。
func ZeroTierInstalled() bool { return FindZeroTierCli() != "" }

// ZeroTierAddress 本机 10 位节点地址（zerotier-cli info 第 3 列）。
func ZeroTierAddress() string {
	out := RunZeroTierCli("info")
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		for i := 0; i < len(f)-1; i++ {
			if f[i] == "info" && len(f[i+1]) == 10 {
				return strings.ToLower(f[i+1])
			}
		}
	}
	return ""
}

// ZeroTierJoin 加入网络。返回 CLI 原始输出供界面显示。
func ZeroTierJoin(networkID string) string {
	return RunZeroTierCli("join", networkID)
}

// ZeroTierNetworks 列出已加入的网络 ID（从 `zerotier-cli listnetworks` 解析）。
func ZeroTierNetworks() []string {
	out := RunZeroTierCli("listnetworks")
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		// 形如: 200 listnetworks <nwid> <name> <mac> <status> ...
		if len(f) >= 3 && f[0] == "200" && f[1] == "listnetworks" && len(f[2]) == 16 {
			ids = append(ids, strings.ToLower(f[2]))
		}
	}
	return ids
}

// ZTAddr ZeroTier 网卡上的一个 IPv4 地址及其网段信息。
type ZTAddr struct {
	Iface     string
	IP        net.IP
	CIDR      string // 网段，如 192.168.42.0/24，用于防火墙限定来源
	Broadcast net.IP // 定向广播地址，用于 UDP 发现
}

// ZeroTierAddrs 枚举 ZeroTier 虚拟网卡上的 IPv4 地址（排除 169.254 链路本地）。
func ZeroTierAddrs() []ZTAddr {
	return adaptersMatching(IsZeroTierIface)
}

// IsZeroTierIface 网卡名是不是 ZeroTier 的。Windows 叫「ZeroTier One [网络ID]」；
// Mac 新版叫 feth 加数字，旧版和 Linux 叫 zt 开头。
func IsZeroTierIface(name string) bool {
	n := strings.ToLower(name)
	if strings.Contains(n, "zerotier") {
		return true
	}
	return runtime.GOOS != "windows" && (strings.HasPrefix(n, "feth") || strings.HasPrefix(n, "zt"))
}

// AllIPv4Addrs 枚举全部非回环 IPv4，找不到 ZeroTier 网卡时兜底用。
func AllIPv4Addrs() []ZTAddr {
	return adaptersMatching(func(string) bool { return true })
}

func adaptersMatching(match func(string) bool) []ZTAddr {
	var out []ZTAddr
	ifs, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		if !match(ifc.Name) {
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
			out = append(out, ZTAddr{
				Iface:     ifc.Name,
				IP:        ip4,
				CIDR:      networkCIDR(ip4, ipn.Mask),
				Broadcast: broadcastOf(ip4, ipn.Mask),
			})
		}
	}
	return out
}

func networkCIDR(ip net.IP, mask net.IPMask) string {
	n := &net.IPNet{IP: ip.Mask(mask), Mask: mask}
	return n.String()
}

func broadcastOf(ip net.IP, mask net.IPMask) net.IP {
	ip4 := ip.To4()
	m := net.IP(mask).To4()
	if ip4 == nil || m == nil {
		return net.IPv4bcast
	}
	b := make(net.IP, 4)
	for i := 0; i < 4; i++ {
		b[i] = ip4[i] | ^m[i]
	}
	return b
}

// LANAddrs 本机局域网地址：私有网段（10/8、172.16/12、192.168/16），
// 排除 ZeroTier 和虚拟机/容器的虚拟网卡。用于同一路由器下直连。
func LANAddrs() []ZTAddr {
	zt := map[string]bool{}
	for _, a := range ZeroTierAddrs() {
		zt[a.IP.String()] = true
	}
	var out []ZTAddr
	for _, a := range AllIPv4Addrs() {
		if zt[a.IP.String()] || IsVirtualIface(a.Iface) || !IsPrivateIPv4(a.IP) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// IsVirtualIface 虚拟机、容器、VPN 之类的虚拟网卡，两台机器上常有同网段，不算局域网。
func IsVirtualIface(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"zerotier", "vethernet", "hyper-v", "vmware", "vmnet", "virtualbox", "vbox",
		"docker", "wsl", "tap-", "tailscale", "wireguard", "openvpn", "npcap", "loopback"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return IsZeroTierIface(name)
}

// IsPrivateIPv4 RFC1918 私有地址。
func IsPrivateIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	switch {
	case ip4[0] == 10:
		return true
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		return true
	case ip4[0] == 192 && ip4[1] == 168:
		return true
	}
	return false
}

// HostCIDR 本机地址带前缀长度，如 192.168.1.10/24，告诉对方「我在哪个网段的哪个 IP」。
func (a ZTAddr) HostCIDR() string {
	if _, n, err := net.ParseCIDR(a.CIDR); err == nil {
		ones, _ := n.Mask.Size()
		return a.IP.String() + "/" + strconv.Itoa(ones)
	}
	return a.IP.String() + "/32"
}

// PreferredListenIP 选一个对外监听地址：优先 ZeroTier 网卡，
// 没有则返回空串（调用方据此提示用户先加入网络）。
func PreferredListenIP() string {
	if a := ZeroTierAddrs(); len(a) > 0 {
		return a[0].IP.String()
	}
	return ""
}
