package meshdesk

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/meshguard"
	"pinming-remote/internal/meshroute"
	"pinming-remote/internal/meshrule"
	"pinming-remote/internal/winsys"
)

type zeroTierRoutes struct {
	overlay []meshguard.OverlayRoute
	dns     []meshrule.ZeroTierDNS
	servers []meshguard.OverlayRoute
	ifaces  map[string]string
}

func readZeroTierRoutes() (zeroTierRoutes, error) {
	networks, err := meshroute.ParseZeroTierNetworks(winsys.RunZeroTierCli("-j", "listnetworks"))
	if err != nil {
		return zeroTierRoutes{}, err
	}
	if len(networks) == 0 {
		return zeroTierRoutes{}, nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return zeroTierRoutes{}, err
	}
	// LUID and MAC identify the virtual adapter even if the user renamed it.
	type adapter struct {
		name string
		mac  string
		luid uint64
	}
	var adapters []adapter
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		row := windows.MibIfRow2{InterfaceIndex: uint32(iface.Index)}
		if windows.GetIfEntry2Ex(0, &row) == nil &&
			(strings.Contains(strings.ToLower(windows.UTF16ToString(row.Description[:])), "zerotier") ||
				strings.HasPrefix(strings.ToLower(iface.Name), "zerotier one [")) {
			adapters = append(adapters, adapter{iface.Name, iface.HardwareAddr.String(), row.InterfaceLuid})
		}
	}
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		return zeroTierRoutes{}, fmt.Errorf("读取 ZeroTier 受管路由：%w", err)
	}
	if table == nil {
		return zeroTierRoutes{}, fmt.Errorf("Windows 路由表为空")
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table.NumEntries > 100000 {
		return zeroTierRoutes{}, fmt.Errorf("Windows 路由表大小异常")
	}
	installed := map[uint64][]netip.Prefix{}
	for _, row := range table.Rows() {
		if row.Loopback != 0 || row.DestinationPrefix.PrefixLength <= 1 {
			continue
		}
		var addr netip.Addr
		switch row.DestinationPrefix.Prefix.Family {
		case windows.AF_INET:
			raw := (*windows.RawSockaddrInet4)(unsafe.Pointer(&row.DestinationPrefix.Prefix))
			addr = netip.AddrFrom4(raw.Addr)
		case windows.AF_INET6:
			raw := (*windows.RawSockaddrInet6)(unsafe.Pointer(&row.DestinationPrefix.Prefix))
			addr = netip.AddrFrom16(raw.Addr)
		}
		prefix := netip.PrefixFrom(addr, int(row.DestinationPrefix.PrefixLength)).Masked()
		if prefix.IsValid() {
			installed[row.InterfaceLuid] = append(installed[row.InterfaceLuid], prefix)
		}
	}
	result := zeroTierRoutes{ifaces: make(map[string]string)}
	prefixes := map[netip.Prefix]uint64{}
	domains := map[string]int{}
	for _, network := range networks {
		var iface adapter
		alias := "ZeroTier One [" + network.ID + "]"
		for _, candidate := range adapters {
			if strings.EqualFold(candidate.name, alias) || strings.EqualFold(candidate.name, network.Device) ||
				(candidate.mac != "" && strings.EqualFold(candidate.mac, network.MAC)) {
				iface = candidate
				break
			}
		}
		if network.Ready && iface.name != "" {
			result.ifaces[network.ID] = iface.name
		}
		for _, prefix := range network.Prefixes {
			luid := uint64(0)
			if network.Ready && slices.Contains(installed[iface.luid], prefix) {
				luid = iface.luid
			}
			if other, exists := prefixes[prefix]; exists && other != luid {
				luid = 0 // A shared prefix must never select an arbitrary network.
			}
			prefixes[prefix] = luid
		}
		if network.DNSDomain != "" {
			domains[network.DNSDomain]++
		}
		result.dns = append(result.dns, meshrule.ZeroTierDNS{Domain: network.DNSDomain, Interface: result.ifaces[network.ID]})
	}
	for prefix, luid := range prefixes {
		result.overlay = append(result.overlay, meshguard.OverlayRoute{Prefix: prefix, LUID: luid})
	}
	slices.SortFunc(result.overlay, func(a, b meshguard.OverlayRoute) int { return strings.Compare(a.Prefix.String(), b.Prefix.String()) })
	for i, network := range networks {
		policy := &result.dns[i]
		if policy.Domain == "" || policy.Interface == "" || domains[policy.Domain] != 1 {
			continue
		}
		for _, ip := range network.DNSServers {
			var best meshguard.OverlayRoute
			for _, route := range result.overlay {
				if route.Prefix.Contains(ip) && (!best.Prefix.IsValid() || route.Prefix.Bits() > best.Prefix.Bits()) {
					best = route
				}
			}
			// Prefer the longest route globally, then check that it belongs to
			// the DNS server's own network. WFP also checks each actual packet.
			if best.LUID == 0 || !slices.Contains(network.Prefixes, best.Prefix) {
				continue
			}
			policy.Servers = append(policy.Servers, ip)
			host := meshguard.OverlayRoute{Prefix: netip.PrefixFrom(ip, ip.BitLen()), LUID: best.LUID}
			if !slices.Contains(result.servers, host) {
				result.servers = append(result.servers, host)
			}
		}
	}
	result.dns = slices.DeleteFunc(result.dns, func(d meshrule.ZeroTierDNS) bool { return d.Domain == "" })
	return result, nil
}
