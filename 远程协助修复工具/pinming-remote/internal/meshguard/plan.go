// Package meshguard owns only XT's persistent WFP sublayer. Closing the watcher
// does not remove filters: only explicitly disabling application protection does.
package meshguard

import (
	"net/netip"

	"pinming-remote/internal/meshrule"
)

type OverlayRoute struct {
	Prefix netip.Prefix
	LUID   uint64
}

type Rule struct {
	Destination   netip.Prefix
	OnInterface   uint64
	Permit        bool
	Overlay       bool
	Application   bool
	BlockLoopback bool
	ExceptPath    string
	Path          string
	IPv6          bool
	DNS           bool
	Port          uint16
	Protocol      uint8
	TUN           uint64
}

// ProtectionOptions describes the verified interfaces and exceptions available
// to the Windows watcher. A missing overlay snapshot must never broaden an
// application or DNS exception.
type ProtectionOptions struct {
	Applications             []meshrule.ApplicationPolicy
	ApplicationTUN           uint64
	DNSTUN                   uint64
	DNSProtection            bool
	DNSPeer                  netip.Addr
	BrowserPaths             []string
	OverlayRoutes            []OverlayRoute
	DNSServers               []OverlayRoute
	OverlayReady             bool
	CorePath                 string
	DNSClientPath            string
	DNSBypassPath            string
	BlockApplicationLoopback bool
}

// BuildProtectionPlan composes the complete persistent policy. DNS protection
// owns DNS ports, not the reachability of an entire ZeroTier subnet. Ordinary
// NAS and router connections therefore remain governed by Windows routing even
// when ZeroTier's adapter or managed-route snapshot is temporarily incomplete.
func BuildProtectionPlan(options ProtectionOptions) ([]Rule, error) {
	manageDNS := options.DNSProtection || len(options.Applications) > 0
	rules, err := PlanWithDNS(options.Applications, options.ApplicationTUN, manageDNS)
	if err != nil {
		return nil, err
	}
	if options.BlockApplicationLoopback {
		for i := range rules {
			rules[i].BlockLoopback = rules[i].Application
		}
	}
	if manageDNS {
		rules = BlockBrowserUDP(rules, options.BrowserPaths)
		var servers []OverlayRoute
		if options.OverlayReady {
			servers = options.DNSServers
		}
		rules = ProtectDNS(rules, options.DNSPeer, options.DNSTUN, servers, options.CorePath, options.DNSClientPath)
		if len(options.BrowserPaths) > 0 && options.ApplicationTUN != 0 && options.DNSPeer.Is4() {
			// Chrome may use plain UDP to the configured XT DNS peer. This
			// application-layer permit does not override the DNS layer.
			rules = append(rules, Rule{Application: true, Permit: true, Protocol: 17,
				Destination: netip.PrefixFrom(options.DNSPeer, 32), OnInterface: options.ApplicationTUN, Port: 53})
		}
		if options.OverlayReady && (len(options.Applications) > 0 || len(options.BrowserPaths) > 0) {
			rules = AllowApplicationOverlay(rules, options.OverlayRoutes)
		}
	}
	return WithDNSBypass(rules, options.DNSBypassPath), nil
}

func Plan(apps []meshrule.ApplicationPolicy, tun uint64) ([]Rule, error) {
	return PlanWithDNS(apps, tun, len(apps) > 0)
}

func PlanWithDNS(apps []meshrule.ApplicationPolicy, tun uint64, dnsProtection bool) ([]Rule, error) {
	if err := meshrule.ValidateApplications(apps); err != nil {
		return nil, err
	}
	if len(apps) == 0 && !dnsProtection {
		return nil, nil
	}
	var rules []Rule
	seen := map[string]bool{}
	for _, app := range apps {
		for _, path := range app.Paths {
			if seen[path] {
				continue
			}
			seen[path] = true
			rules = append(rules, Rule{Application: true, Path: path, TUN: tun}, Rule{Application: true, Path: path, IPv6: true})
		}
	}
	// System DNS is shared by processes. Block external plaintext DNS globally;
	// localhost remains available and mihomo uses exit-bound numeric DoH endpoints.
	rules = append(rules, Rule{DNS: true, TUN: tun}, Rule{DNS: true, IPv6: true}, Rule{Port: 853, TUN: tun}, Rule{Port: 853, IPv6: true})
	return rules, nil
}

// PlanApplications delegates only app routes to another verified TUN; shared DNS
// belongs to its owner. With no TUN, only loopback proxies are accessible.
func PlanApplications(apps []meshrule.ApplicationPolicy, tun uint64) ([]Rule, error) {
	rules, err := PlanWithDNS(apps, tun, false)
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, nil
	}
	return rules[:len(rules)-4], nil
}
func WithDNSBypass(rules []Rule, path string) []Rule {
	for i := range rules {
		if rules[i].Path == "" && (rules[i].DNS || rules[i].Port == 853) {
			rules[i].ExceptPath = path
		}
	}
	return rules
}

// ProtectDNS narrows the TUN exception to XT's DNS peer and allows only
// enrolled DNS servers over their own ZeroTier adapter. Windows' DNS Client
// needs the same narrow exception for ZeroTier's native NRPT rules.
func ProtectDNS(rules []Rule, tunPeer netip.Addr, tun uint64, servers []OverlayRoute, core, dnsClient string) []Rule {
	for i := range rules {
		if rules[i].Path == "" && (rules[i].DNS || rules[i].Port == 853) {
			rules[i].TUN = 0
		}
	}
	if tun != 0 && tunPeer.Is4() {
		rules = append(rules, Rule{Destination: netip.PrefixFrom(tunPeer, 32), OnInterface: tun, Port: 53, Permit: true})
	}
	for _, server := range servers {
		if server.LUID == 0 || !server.Prefix.IsSingleIP() {
			continue
		}
		for _, path := range []string{core, dnsClient} {
			if path != "" {
				rules = append(rules, Rule{Path: path, IPv6: server.Prefix.Addr().Is6(), Destination: server.Prefix, OnInterface: server.LUID, Port: 53, Permit: true})
			}
		}
	}
	return rules
}

// TrustedOverlayRoutes must receive the complete snapshot, including pending
// routes. A parent prefix cannot grant access to a pending or differently routed
// child. Omit the parent exception so both application and native IPv6 guards
// remain closed when route ownership cannot be verified. The input is unchanged.
func TrustedOverlayRoutes(routes []OverlayRoute) []OverlayRoute {
	var trusted []OverlayRoute
	for _, route := range routes {
		if route.LUID == 0 || !route.Prefix.IsValid() {
			continue
		}
		conflict := false
		for _, other := range routes {
			if other.Prefix.IsValid() && other.Prefix.Bits() >= route.Prefix.Bits() &&
				route.Prefix.Contains(other.Prefix.Addr()) && other.LUID != route.LUID {
				conflict = true
				break
			}
		}
		if !conflict {
			trusted = append(trusted, route)
		}
	}
	return trusted
}

// Trusted overlay traffic can cross the application layer on its own adapter.
// Ordinary processes have no application block.
func AllowApplicationOverlay(rules []Rule, routes []OverlayRoute) []Rule {
	for _, route := range TrustedOverlayRoutes(routes) {
		rules = append(rules, Rule{Application: true, Destination: route.Prefix, OnInterface: route.LUID, IPv6: route.Prefix.Addr().Is6(), Permit: true})
	}
	return rules
}

// Browser WebRTC may use arbitrary UDP ports. Block browser UDP regardless
// of the public interface, since smart rules can send TUN traffic direct.
// The application layer still permits loopback and verified ZeroTier routes.
func BlockBrowserUDP(rules []Rule, paths []string) []Rule {
	for _, path := range paths {
		rules = append(rules, Rule{Application: true, Path: path, Protocol: 17},
			Rule{Application: true, Path: path, Protocol: 17, IPv6: true})
	}
	return rules
}
