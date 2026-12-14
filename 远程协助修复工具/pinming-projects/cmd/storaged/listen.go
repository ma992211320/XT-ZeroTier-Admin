package main

import "strings"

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
func bindAddrs(ztIP string, lan []string) []string {
	var out []string
	if ztIP != "" {
		out = append(out, ztIP)
	}
	for _, ip := range lan {
		if ip != ztIP && ip != "127.0.0.1" {
			out = append(out, ip)
		}
	}
	return append(out, "127.0.0.1")
}

// firewallRemote 防火墙来源限定：虚拟网段，局域网直连时再加 LocalSubnet（本机所在子网）。
// 两样都没有返回空串，调用方据此不放行，绝不无差别敞开端口。
func firewallRemote(ztCIDR string, lanOn bool) string {
	var parts []string
	if ztCIDR != "" {
		parts = append(parts, ztCIDR)
	}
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
