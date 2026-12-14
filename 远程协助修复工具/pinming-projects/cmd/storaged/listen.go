package main

import (
	"net"
	"net/netip"
	"sort"
	"strings"

	"pinming-projects/internal/winsys"
)

// listenCoversZT 当前监听是否包含成员会连的虚拟网地址。
func listenCoversZT(listenIP string, listenAddrs []string, ztIP string) bool {
	if ztIP == "" {
		return true
	}
	if listenIP == ztIP {
		return true
	}
	for _, a := range listenAddrs {
		if a == ztIP {
			return true
		}
	}
	return false
}

// needRebindListen 虚拟网已有 IP 但服务没听在那上面。
func needRebindListen(listenIP string, listenAddrs []string, ztIP string) bool {
	return ztIP != "" && !listenCoversZT(listenIP, listenAddrs, ztIP)
}

// bindAddrs 要监听的地址：虚拟网地址在前（对外报它），再是局域网直连地址，最后回环。
func bindAddrs(zt []winsys.ZTAddr, lan []string) []string {
	var out []string
	seen := make(map[string]bool, len(zt)+len(lan))
	add := func(ip net.IP) {
		if ip == nil || !ip.IsGlobalUnicast() {
			return
		}
		addr := ip.String()
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	for _, a := range zt {
		add(a.IP.To4())
	}
	for _, ip := range lan {
		add(net.ParseIP(ip).To4())
	}
	return append(out, "127.0.0.1")
}

// firewallRemote 防火墙来源限定：虚拟网段，局域网直连时再加 LocalSubnet（本机所在子网）。
// 两样都没有返回空串，调用方据此不放行，绝不无差别敞开端口。
func firewallRemote(zt []winsys.ZTAddr, lanOn bool) string {
	seen := make(map[netip.Prefix]bool, len(zt))
	parts := make([]string, 0, len(zt)+1)
	for _, a := range zt {
		ip, ok := netip.AddrFromSlice(a.IP.To4())
		if !ok || !ip.IsGlobalUnicast() {
			continue
		}
		prefix, err := netip.ParsePrefix(a.CIDR)
		if err != nil || prefix.Bits() == 0 || !prefix.Contains(ip) {
			continue
		}
		prefix = prefix.Masked()
		if !seen[prefix] {
			seen[prefix] = true
			parts = append(parts, prefix.String())
		}
	}
	sort.Strings(parts)
	if lanOn {
		parts = append(parts, "LocalSubnet")
	}
	return strings.Join(parts, ",")
}

// sameAddrSet 两组监听地址是否一致（不看顺序）。
func sameAddrSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		if m[x] == 0 {
			return false
		}
		m[x]--
	}
	return true
}
