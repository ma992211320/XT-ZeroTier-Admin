// Package meshtunaddr selects a non-overlapping fake-IP pool. In the bundled
// mihomo v1.19.32, DNS fake-ip-range also determines the TUN IPv4 /30 address.
package meshtunaddr

import (
	"fmt"
	"net/netip"
	"strings"
)

var benchmark = netip.MustParsePrefix("198.18.0.0/15")

// Prefer the second /16, away from mihomo's common default. Each pool holds
// 4096 addresses; neither public Internet nor private LAN space is allocated.
func Candidates() []string {
	var result []string
	for _, second := range []int{19, 18} {
		for third := 16; third < 256; third += 16 {
			result = append(result, fmt.Sprintf("198.%d.%d.1/20", second, third))
		}
		result = append(result, fmt.Sprintf("198.%d.0.1/20", second))
	}
	return result
}

func Validate(value string) error {
	for _, candidate := range Candidates() {
		if value == candidate {
			return nil
		}
	}
	return fmt.Errorf("无效的 XT TUN 地址池：%s", value)
}

func Relevant(prefix netip.Prefix) bool {
	return prefix.IsValid() && prefix.Addr().Is4() && prefix.Overlaps(benchmark)
}

func Select(occupied []netip.Prefix, rejected map[string]bool) (string, error) {
	for _, prefix := range occupied {
		if !prefix.IsValid() {
			return "", fmt.Errorf("系统返回无效网段，未选择 TUN 地址")
		}
	}
	for _, candidate := range Candidates() {
		if rejected[candidate] {
			continue
		}
		pool := netip.MustParsePrefix(candidate).Masked()
		conflict := false
		for _, used := range occupied {
			if used.Overlaps(pool) {
				conflict = true
				break
			}
		}
		if !conflict {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("198.18.0.0/15 中没有可避开现有地址、路由及失败记录的 XT 地址池；保持阻断，请查看内核启动诊断")
}

// Retry only the Windows duplicate IPv4-assignment failure, never unrelated
// permissions, DNS, route, port, driver or controller errors.
func IsAddressCollision(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "set ipv4 address:") && (strings.Contains(message, "already exists") || strings.Contains(message, "已存在"))
}

// DNSPeer is the internal DNS peer exposed by the bundled sing-tun stack; it is
// not a socket bound to the host's port 53. Only XT's whitelisted pools qualify.
func DNSPeer(value string) (string, error) {
	if err := Validate(value); err != nil {
		return "", err
	}
	return netip.MustParsePrefix(value).Addr().Next().String(), nil
}
func IsDNSPeer(ip string) bool {
	for _, pool := range Candidates() {
		peer, _ := DNSPeer(pool)
		if peer == ip {
			return true
		}
	}
	return false
}
