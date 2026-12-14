package main

// 访问控制：/lockinfo 含锁号、硬件号、授权和客户端 IP/机器名，不能对整个局域网/公网敞开。
// 默认只放行本机回环和 ZeroTier 网卡所在网段；协助端本来就要求加入同一个 ZeroTier 网，
// 旧协助端不用改。现场确需局域网直连时用 -allow 追加网段（-allow any 恢复旧的全放行）。

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"pinming-remote/internal/winsys"
)

type allowList struct {
	any   bool
	extra []*net.IPNet

	mu     sync.Mutex
	zt     []*net.IPNet
	ztAt   time.Time
	denied map[string]bool // 每个被拒 IP 只记一次日志
}

// parseAllow 解析 -allow：逗号分隔的 CIDR 或单个 IP，"any" 表示不限制。
func parseAllow(s string) (*allowList, error) {
	al := &allowList{denied: map[string]bool{}}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.EqualFold(part, "any") {
			al.any = true
			continue
		}
		if !strings.Contains(part, "/") {
			if ip := net.ParseIP(part); ip != nil && ip.To4() != nil {
				part += "/32"
			}
		}
		_, n, err := net.ParseCIDR(part)
		if err != nil {
			return nil, fmt.Errorf("-allow 里的 %q 不是有效的 IP 或网段", part)
		}
		al.extra = append(al.extra, n)
	}
	return al, nil
}

// ztNets 缓存 30 秒：ZeroTier 晚于 Agent 启动、或换了网，都能自动跟上。
func (a *allowList) ztNets() []*net.IPNet {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ztAt.IsZero() || time.Since(a.ztAt) > 30*time.Second {
		a.zt = winsys.ZeroTierAdapterNets()
		a.ztAt = time.Now()
	}
	return a.zt
}

func (a *allowList) allowed(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if a.any || ip.IsLoopback() {
		return true
	}
	for _, n := range a.extra {
		if n.Contains(ip) {
			return true
		}
	}
	for _, n := range a.ztNets() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// describe 给自检和日志看的放行范围。
func (a *allowList) describe() string {
	if a.any {
		return "不限制（-allow any）"
	}
	parts := []string{"本机"}
	zt := a.ztNets()
	if len(zt) == 0 {
		parts = append(parts, "ZeroTier 网段（网卡暂无 IP，起来后自动放行）")
	}
	for _, n := range zt {
		parts = append(parts, "ZeroTier "+n.String())
	}
	for _, n := range a.extra {
		parts = append(parts, n.String())
	}
	return strings.Join(parts, "、")
}

// firewallRemote 返回防火墙规则的 remoteip 取值；空串表示暂时没有可放行的网段。
func (a *allowList) firewallRemote() string {
	if a.any {
		return "any"
	}
	var parts []string
	for _, n := range a.ztNets() {
		parts = append(parts, n.String())
	}
	for _, n := range a.extra {
		parts = append(parts, n.String())
	}
	return strings.Join(parts, ",")
}

func (a *allowList) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		ip := net.ParseIP(host)
		if !a.allowed(ip) {
			a.mu.Lock()
			first := !a.denied[host]
			a.denied[host] = true
			a.mu.Unlock()
			if first {
				fmt.Printf("[%s] 拒绝 %s 访问（不在放行范围：%s）\n", time.Now().Format("01-02 15:04:05"), host, a.describe())
			}
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "forbidden: 只允许本机和 ZeroTier 网段访问，现场需要可用 -allow 追加网段",
			})
			return
		}
		h.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// 防火墙：7800 有品茗现成规则，7810 没有。规则只对放行网段开，不再 remoteip=any。
// ZeroTier 网段变化时重建规则；没有管理员权限只提示一次命令。
// ---------------------------------------------------------------------------

func firewallRuleName(p int) string {
	return fmt.Sprintf("PinmingLockAgent %d", p)
}

func keepFirewall(p int, al *allowList) {
	applied := ""
	warned := false
	for {
		remote := al.firewallRemote()
		switch {
		case remote == "":
			if !warned {
				fmt.Println("防火墙: ZeroTier 网卡还没有 IP，暂不放行；网卡起来后自动添加规则。")
				warned = true
			}
		case remote != applied:
			if err := applyFirewall(p, remote); err != nil {
				if !warned {
					fmt.Printf("防火墙: 未能自动放行 %d（需要管理员）。请管理员执行：\n", p)
					fmt.Printf("  netsh advfirewall firewall add rule name=\"%s\" dir=in action=allow protocol=TCP localport=%d remoteip=%s profile=any\n",
						firewallRuleName(p), p, remote)
					warned = true
				}
			} else {
				fmt.Printf("防火墙: 入站规则「%s」只放行 %s\n", firewallRuleName(p), remote)
				applied = remote
				warned = false
			}
		}
		time.Sleep(time.Minute)
	}
}

func applyFirewall(p int, remote string) error {
	name := firewallRuleName(p)
	_, _ = winsys.RunHidden(10*time.Second, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+name)
	_, err := winsys.RunHidden(10*time.Second, "netsh", "advfirewall", "firewall", "add", "rule",
		"name="+name, "dir=in", "action=allow", "protocol=TCP",
		fmt.Sprintf("localport=%d", p), "remoteip="+remote, "profile=any")
	return err
}

func removeFirewall(p int) {
	_, _ = winsys.RunHidden(10*time.Second, "netsh", "advfirewall", "firewall", "delete", "rule", "name="+firewallRuleName(p))
}
