package meshdesk

import (
	"fmt"
	"net"
	"net/netip"
	"strings"

	"pinming-remote/internal/meshguard"
)

// Require the exact configured interface, up with an IPv4 address. Never pick
// another VPN, a similarly named adapter, or a physical NIC as a fallback.
func readyTUN(pool string) (uint64, error) {
	expected, err := netip.ParsePrefix(pool)
	if err != nil {
		return 0, fmt.Errorf("尚未确定 XTMesh 本次启动的地址池")
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return 0, fmt.Errorf("读取 Windows 网卡失败：%w", err)
	}
	for _, iface := range interfaces {
		if !strings.EqualFold(iface.Name, "XTMesh") {
			continue
		}
		if iface.Flags&net.FlagUp == 0 {
			return 0, fmt.Errorf("XTMesh 网卡已创建但尚未启用，索引 %d", iface.Index)
		}
		addresses, err := iface.Addrs()
		if err != nil {
			return 0, fmt.Errorf("读取 XTMesh 网卡地址失败：%w", err)
		}
		ipv4 := false
		for _, addr := range addresses {
			ip, _, e := net.ParseCIDR(addr.String())
			if e == nil && ip.To4() != nil && ip.String() == expected.Addr().String() {
				ipv4 = true
			}
		}
		if !ipv4 {
			return 0, fmt.Errorf("XTMesh 网卡已创建但预期 IPv4 %s 尚未就绪，索引 %d", expected.Addr(), iface.Index)
		}
		luid, err := meshguard.InterfaceLUID(iface.Index)
		if err != nil {
			return 0, err
		}
		if luid == 0 {
			return 0, fmt.Errorf("XTMesh 网卡 LUID 无效")
		}
		return luid, nil
	}
	return 0, fmt.Errorf("尚未发现 XTMesh 虚拟网卡；保持阻断，等待内核完成 TUN 初始化")
}
