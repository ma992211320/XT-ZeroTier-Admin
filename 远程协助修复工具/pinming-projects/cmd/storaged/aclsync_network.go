package main

import (
	"sort"

	"pinming-projects/internal/winsys"
)

// An explicit empty list clears the previous snapshot when ZeroTier is removed.
// Never fall back to LAN addresses or use the request's public source address.
func storageHostNetwork(adapters []winsys.ZTAddr) map[string]any {
	unique := make(map[string]struct{})
	for _, adapter := range adapters {
		ip := adapter.IP.To4()
		if !winsys.IsZeroTierIface(adapter.Iface) || ip == nil || ip[0] >= 224 || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		unique[ip.String()] = struct{}{}
	}
	ips := make([]string, 0, len(unique))
	for ip := range unique {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	if len(ips) > 16 {
		ips = ips[:16]
	}
	return map[string]any{"zerotier_ips": ips}
}
