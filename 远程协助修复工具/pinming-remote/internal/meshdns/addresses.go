package meshdns

import (
	"fmt"
	"net/netip"
	"strings"
	"unicode"
)

func splitDNSAddresses(addresses []string) (v4, v6 []string, err error) {
	seen := map[netip.Addr]bool{}
	for _, raw := range addresses {
		address, e := netip.ParseAddr(raw)
		if e != nil {
			return nil, nil, fmt.Errorf("无效 DNS 地址 %q：%w", raw, e)
		}
		address = address.Unmap()
		if seen[address] {
			continue
		}
		seen[address] = true
		if address.Is4() {
			v4 = append(v4, address.String())
		} else {
			v6 = append(v6, address.String())
		}
	}
	return
}

func parseStaticDNS(raw string) ([]string, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == ';' })
	v4, _, err := splitDNSAddresses(fields)
	if err != nil {
		return nil, err
	}
	if len(v4) == 0 {
		return nil, fmt.Errorf("静态配置未包含可保存的 IPv4 DNS：%q", raw)
	}
	return v4, nil
}
