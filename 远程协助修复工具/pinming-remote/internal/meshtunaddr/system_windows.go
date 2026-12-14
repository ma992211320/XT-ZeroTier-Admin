package meshtunaddr

import (
	"fmt"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Entry struct {
	Source    string `json:"source"`
	Interface uint32 `json:"interface"`
	Prefix    string `json:"prefix"`
}

// Read-only IP Helper queries include OS-held address rows, even when a NIC
// is not up. Do not delete/reset adapters or alter another program's addresses.
func Occupied() ([]netip.Prefix, []Entry, error) {
	var addresses *windows.MibUnicastIpAddressTable
	if err := windows.GetUnicastIpAddressTable(windows.AF_INET, &addresses); err != nil {
		return nil, nil, fmt.Errorf("读取 Windows IPv4 地址表失败：%w", err)
	}
	if addresses == nil {
		return nil, nil, fmt.Errorf("Windows IPv4 地址表为空指针")
	}
	defer windows.FreeMibTable(unsafe.Pointer(addresses))
	if addresses.NumEntries > 100000 {
		return nil, nil, fmt.Errorf("Windows IPv4 地址表大小异常")
	}
	var prefixes []netip.Prefix
	var entries []Entry
	for _, row := range unsafe.Slice(&addresses.Table[0], addresses.NumEntries) {
		if row.Address.Family != windows.AF_INET {
			continue
		}
		if row.OnLinkPrefixLength > 32 {
			return nil, nil, fmt.Errorf("接口 %d 的 IPv4 前缀长度无效", row.InterfaceIndex)
		}
		addr := (*windows.RawSockaddrInet4)(unsafe.Pointer(&row.Address))
		prefix := netip.PrefixFrom(netip.AddrFrom4(addr.Addr), int(row.OnLinkPrefixLength)).Masked()
		if Relevant(prefix) {
			prefixes = append(prefixes, prefix)
			entries = append(entries, Entry{"address", row.InterfaceIndex, prefix.String()})
		}
	}
	var routes *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &routes); err != nil {
		return nil, nil, fmt.Errorf("读取 Windows IPv4 路由表失败：%w", err)
	}
	if routes == nil {
		return nil, nil, fmt.Errorf("Windows IPv4 路由表为空指针")
	}
	defer windows.FreeMibTable(unsafe.Pointer(routes))
	if routes.NumEntries > 100000 {
		return nil, nil, fmt.Errorf("Windows IPv4 路由表大小异常")
	}
	for _, row := range routes.Rows() {
		bits := row.DestinationPrefix.PrefixLength
		// Default/split-default routes carry Internet traffic, not address
		// reservations. Relevant specific routes prevent fake-IP overlap.
		if bits < 15 {
			continue
		}
		if bits > 32 {
			return nil, nil, fmt.Errorf("接口 %d 的 IPv4 路由前缀长度无效", row.InterfaceIndex)
		}
		if row.DestinationPrefix.Prefix.Family != windows.AF_INET {
			continue
		}
		addr := (*windows.RawSockaddrInet4)(unsafe.Pointer(&row.DestinationPrefix.Prefix))
		prefix := netip.PrefixFrom(netip.AddrFrom4(addr.Addr), int(bits)).Masked()
		if Relevant(prefix) {
			prefixes = append(prefixes, prefix)
			entries = append(entries, Entry{"route", row.InterfaceIndex, prefix.String()})
		}
	}
	return prefixes, entries, nil
}
