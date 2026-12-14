package meshroute

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// ZeroTierNetwork is the portion of the local service's listnetworks response
// used to keep member traffic and managed DNS out of the Internet exit.
type ZeroTierNetwork struct {
	ID         string
	Device     string
	MAC        string
	Ready      bool
	Prefixes   []netip.Prefix
	DNSDomain  string
	DNSServers []netip.Addr
}

func ParseZeroTierNetworks(raw string) ([]ZeroTierNetwork, error) {
	var networks []struct {
		ID           string   `json:"nwid"`
		Device       string   `json:"portDeviceName"`
		MAC          string   `json:"mac"`
		Status       string   `json:"status"`
		AllowManaged bool     `json:"allowManaged"`
		AllowGlobal  bool     `json:"allowGlobal"`
		AllowDNS     bool     `json:"allowDNS"`
		Addresses    []string `json:"assignedAddresses"`
		Routes       []struct {
			Target string `json:"target"`
		} `json:"routes"`
		DNS struct {
			Domain  string   `json:"domain"`
			Servers []string `json:"servers"`
		} `json:"dns"`
	}
	if err := json.Unmarshal([]byte(raw), &networks); err != nil || networks == nil {
		return nil, fmt.Errorf("无法读取 ZeroTier 已加入网络")
	}
	out := make([]ZeroTierNetwork, 0, len(networks))
	for _, n := range networks {
		if !isHex(n.ID, 16) || (n.Status != "OK" && n.Status != "PORT_ERROR" && n.Status != "REQUESTING_CONFIGURATION") {
			continue
		}
		item := ZeroTierNetwork{ID: strings.ToLower(n.ID), Device: n.Device, MAC: n.MAC, Ready: n.Status == "OK"}
		seen := map[netip.Prefix]bool{}
		add := func(p netip.Prefix) {
			p = p.Masked()
			if !seen[p] {
				item.Prefixes = append(item.Prefixes, p)
				seen[p] = true
			}
		}
		for _, address := range n.Addresses {
			if p, ok := zeroTierPrefix(address, n.AllowGlobal); ok {
				if n.AllowManaged {
					add(p)
				}
			}
		}
		if n.AllowManaged {
			for _, route := range n.Routes {
				if p, ok := zeroTierPrefix(route.Target, n.AllowGlobal); ok {
					add(p)
				}
			}
		}
		if n.AllowDNS {
			item.DNSDomain = dnsSuffix(n.DNS.Domain)
			if item.DNSDomain != "" {
				for _, server := range n.DNS.Servers {
					a, err := netip.ParseAddr(server)
					if err == nil && a.Zone() == "" && a.IsGlobalUnicast() && !a.Is4In6() {
						item.DNSServers = append(item.DNSServers, a)
					}
				}
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func zeroTierPrefix(value string, allowGlobal bool) (netip.Prefix, bool) {
	p, err := netip.ParsePrefix(value)
	if err != nil || p.Addr().Is4In6() || p.Bits() <= 1 || !p.Addr().IsGlobalUnicast() || !p.Masked().Addr().IsGlobalUnicast() {
		return netip.Prefix{}, false
	}
	if allowGlobal {
		return p, true
	}
	for _, local := range zeroTierLocalRanges {
		if p.Bits() >= local.Bits() && local.Contains(p.Masked().Addr()) {
			return p, true
		}
	}
	return netip.Prefix{}, false
}

var zeroTierLocalRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fc00::/7"),
}

func dnsSuffix(raw string) string {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if name == "" || len(name) > 253 || name == "invalid" || strings.HasSuffix(name, ".invalid") {
		return ""
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return ""
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return ""
			}
		}
	}
	if suffix, icann := publicsuffix.PublicSuffix(name); icann && suffix == name {
		return ""
	}
	return name
}
