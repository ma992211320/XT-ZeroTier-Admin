package meshguard

import (
	"net/netip"
	"slices"
	"testing"

	"pinming-remote/internal/meshrule"
)

const (
	planBrowser = `C:\Browser\chrome.exe`
	planApp     = `C:\Tools\claude.exe`
	planCore    = `C:\XT\XTMeshCore.exe`
	planDNS     = `C:\Windows\System32\svchost.exe`
	planMount   = `C:\Mount\mount.exe`
)

type guardPacket struct {
	path     string
	remote   netip.Addr
	port     uint16
	protocol uint8
	luid     uint64
}

func packet(path, remote string, port uint16, protocol uint8, luid uint64) guardPacket {
	return guardPacket{path, netip.MustParseAddr(remote), port, protocol, luid}
}

// The removed production policy remains a test fixture so that regression
// checks demonstrate the old failure and exercise replacement of old filters.
func legacyOverlayRules(routes []OverlayRoute) []Rule {
	var rules []Rule
	for _, route := range routes {
		rule := Rule{Destination: route.Prefix, IPv6: route.Prefix.Addr().Is6(), Overlay: true}
		rules = append(rules, rule)
		if route.LUID != 0 {
			rule.OnInterface, rule.Permit = route.LUID, true
			rules = append(rules, rule)
		}
	}
	return rules
}

// blockedByXT models only this product's persistent WFP filters, not routing or
// other Windows firewalls. In each sublayer the highest-weight matching filter
// terminates evaluation. Its soft permit cannot override another sublayer's
// block. Match conditions and ordering mirror add in wfp_windows_amd64.go.
func blockedByXT(rules []Rule, packet guardPacket) bool {
	type decision struct {
		matched bool
		weight  int
		permit  bool
	}
	var layers [3]decision
	for _, rule := range rules {
		if rule.IPv6 != packet.remote.Is6() || (!rule.BlockLoopback && packet.remote.IsLoopback()) {
			continue
		}
		if (rule.Path != "" && rule.Path != packet.path) || (rule.ExceptPath != "" && rule.ExceptPath == packet.path) {
			continue
		}
		port := rule.Port
		if rule.DNS && port == 0 {
			port = 53
		}
		if (port != 0 && port != packet.port) || (rule.Protocol != 0 && rule.Protocol != packet.protocol) {
			continue
		}
		if (!rule.IPv6 && rule.TUN != 0 && rule.TUN == packet.luid) ||
			(rule.OnInterface != 0 && rule.OnInterface != packet.luid) ||
			(rule.Destination.IsValid() && !rule.Destination.Contains(packet.remote)) {
			continue
		}
		layer, weight := 0, 8
		if rule.Permit {
			weight = 14
		}
		if rule.Application {
			layer = 2
		}
		if rule.Overlay {
			layer, weight = 1, rule.Destination.Bits()*2
			if rule.Permit {
				weight++
			}
		}
		if !layers[layer].matched || weight > layers[layer].weight {
			layers[layer] = decision{true, weight, rule.Permit}
		}
	}
	for _, layer := range layers {
		if layer.matched && !layer.permit {
			return true
		}
	}
	return false
}

func guardOptions() ProtectionOptions {
	return ProtectionOptions{
		DNSProtection: true, ApplicationTUN: 11, DNSTUN: 11,
		DNSPeer:      netip.MustParseAddr("198.19.16.2"),
		BrowserPaths: []string{planBrowser}, OverlayReady: true,
		OverlayRoutes: []OverlayRoute{{netip.MustParsePrefix("192.168.42.0/24"), 21}},
		DNSServers: []OverlayRoute{
			{netip.MustParsePrefix("192.168.42.53/32"), 21},
			{netip.MustParsePrefix("fd00:192::53/128"), 21},
		},
		CorePath: planCore, DNSClientPath: planDNS,
	}
}

func assertPacket(t *testing.T, options ProtectionOptions, packet guardPacket, blocked bool) {
	t.Helper()
	rules, err := BuildProtectionPlan(options)
	if err != nil {
		t.Fatal(err)
	}
	if got := blockedByXT(rules, packet); got != blocked {
		t.Fatalf("packet %+v: blocked=%v, want %v; rules=%+v", packet, got, blocked, rules)
	}
}

func TestProductionDNSPlanDoesNotBlockNASOrRouterWithIncompleteOverlay(t *testing.T) {
	scenarios := []struct {
		name   string
		routes []OverlayRoute
		ready  bool
	}{
		{"ready", []OverlayRoute{{netip.MustParsePrefix("192.168.42.0/24"), 21}}, true},
		{"pending-network", []OverlayRoute{{netip.MustParsePrefix("192.168.42.0/24"), 0}}, true},
		{"pending-hosts", []OverlayRoute{{netip.MustParsePrefix("192.168.42.0/24"), 21}, {netip.MustParsePrefix("192.168.42.142/32"), 0}, {netip.MustParsePrefix("192.168.42.151/32"), 0}}, true},
		{"overlapping-networks", []OverlayRoute{{netip.MustParsePrefix("192.168.42.0/24"), 21}, {netip.MustParsePrefix("192.168.42.128/25"), 22}}, true},
		{"same-prefix-conflict", []OverlayRoute{{netip.MustParsePrefix("192.168.42.0/24"), 21}, {netip.MustParsePrefix("192.168.42.0/24"), 22}}, true},
		{"unavailable-snapshot", nil, false},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			for _, tun := range []uint64{0, 11} {
				options := guardOptions()
				options.ApplicationTUN, options.DNSTUN = tun, tun
				options.OverlayRoutes, options.OverlayReady = scenario.routes, scenario.ready
				for _, luid := range []uint64{0, 21, 22, 77} {
					for _, request := range []guardPacket{
						packet(planMount, "192.168.42.142", 445, 6, luid),
						packet(planMount, "192.168.42.142", 5006, 6, luid),
						packet(planBrowser, "192.168.42.151", 80, 6, luid),
						packet(planBrowser, "192.168.42.151", 443, 6, luid),
					} {
						assertPacket(t, options, request, false)
					}
				}
			}
		})
	}
	// Confirm the evaluator actually detects the old longest-prefix failure.
	legacy := legacyOverlayRules(scenarios[2].routes)
	if !blockedByXT(legacy, packet(planMount, "192.168.42.142", 445, 6, 21)) ||
		blockedByXT(legacy, packet(planMount, "192.168.42.140", 445, 6, 21)) {
		t.Fatal("legacy overlay arbitration must distinguish the pending host from its healthy parent")
	}
}

func TestProductionPlanRetainsScopedDNSAndBrowserProtection(t *testing.T) {
	options := guardOptions()
	for _, protocol := range []uint8{6, 17} {
		for _, address := range []string{"1.1.1.1", "2606:4700:4700::1111", "192.168.42.142"} {
			for _, port := range []uint16{53, 853} {
				assertPacket(t, options, packet(planMount, address, port, protocol, 21), true)
			}
		}
		assertPacket(t, options, packet(planBrowser, "198.19.16.2", 53, protocol, 11), false)
		assertPacket(t, options, packet(planBrowser, "198.19.16.2", 53, protocol, 77), true)
		for _, address := range []string{"192.168.42.53", "fd00:192::53"} {
			for _, path := range []string{planCore, planDNS} {
				assertPacket(t, options, packet(path, address, 53, protocol, 21), false)
				assertPacket(t, options, packet(path, address, 53, protocol, 77), true)
				assertPacket(t, options, packet(path, address, 853, protocol, 21), true)
			}
			assertPacket(t, options, packet(planBrowser, address, 53, protocol, 21), true)
		}
	}
	for _, luid := range []uint64{11, 21, 77} {
		assertPacket(t, options, packet(planBrowser, "1.1.1.1", 443, 17, luid), true)
	}
	assertPacket(t, options, packet(planBrowser, "2606:4700:4700::1111", 443, 17, 77), true)
	assertPacket(t, options, packet(planBrowser, "192.168.42.151", 443, 17, 21), false)
	assertPacket(t, options, packet(planBrowser, "192.168.42.151", 443, 17, 77), true)
	assertPacket(t, options, packet(planMount, "1.1.1.1", 443, 17, 77), false)
	assertPacket(t, options, packet(planBrowser, "198.19.16.2", 853, 17, 11), true)
	options.OverlayReady = false
	assertPacket(t, options, packet(planDNS, "192.168.42.53", 53, 17, 21), true)
	options.DNSTUN = 0
	assertPacket(t, options, packet(planBrowser, "198.19.16.2", 53, 17, 11), true)
	options = guardOptions()
	options.DNSBypassPath = planCore
	assertPacket(t, options, packet(planCore, "1.1.1.1", 53, 17, 77), false)
	assertPacket(t, options, packet(planMount, "1.1.1.1", 53, 17, 77), true)
}

func TestProductionPlanKeepsApplicationFailClosedAndLoopbackPolicy(t *testing.T) {
	options := guardOptions()
	options.Applications = []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{planApp}}}
	options.DNSProtection = false // Applications still require shared DNS protection.
	assertPacket(t, options, packet(planApp, "1.1.1.1", 443, 6, 11), false)
	assertPacket(t, options, packet(planApp, "1.1.1.1", 443, 6, 77), true)
	assertPacket(t, options, packet(planApp, "2606:4700:4700::1111", 443, 6, 11), true)
	assertPacket(t, options, packet(planApp, "192.168.42.142", 445, 6, 21), false)
	assertPacket(t, options, packet(planApp, "192.168.42.142", 445, 6, 77), true)
	assertPacket(t, options, packet(planMount, "1.1.1.1", 53, 17, 11), true)
	assertPacket(t, options, packet(planApp, "127.0.0.1", 8080, 6, 0), false)
	options.BlockApplicationLoopback = true
	assertPacket(t, options, packet(planApp, "127.0.0.1", 8080, 6, 0), true)
	assertPacket(t, options, packet(planMount, "127.0.0.1", 8080, 6, 0), false)
	options.ApplicationTUN = 0
	assertPacket(t, options, packet(planApp, "1.1.1.1", 443, 6, 11), true)
	options.DNSBypassPath = planApp
	assertPacket(t, options, packet(planApp, "1.1.1.1", 53, 17, 77), true)
	options.OverlayReady = false
	assertPacket(t, options, packet(planApp, "192.168.42.142", 445, 6, 21), true)
}

func TestProductionPlanDoesNotTrustConflictingParentOverlayExceptions(t *testing.T) {
	parent := OverlayRoute{netip.MustParsePrefix("192.168.42.0/24"), 21}
	tests := []struct {
		name    string
		routes  []OverlayRoute
		luid    uint64
		blocked bool
	}{
		{"pending-host", []OverlayRoute{parent, {netip.MustParsePrefix("192.168.42.142/32"), 0}}, 21, true},
		{"other-network-parent", []OverlayRoute{parent, {netip.MustParsePrefix("192.168.42.128/25"), 22}}, 21, true},
		{"other-network-child", []OverlayRoute{parent, {netip.MustParsePrefix("192.168.42.128/25"), 22}}, 22, false},
		{"same-prefix-conflict", []OverlayRoute{parent, {parent.Prefix, 22}}, 21, true},
		{"same-prefix-pending", []OverlayRoute{parent, {parent.Prefix, 0}}, 21, true},
		{"same-interface-child", []OverlayRoute{parent, {netip.MustParsePrefix("192.168.42.128/25"), 21}}, 21, false},
		{"pending-parent-ready-child", []OverlayRoute{{netip.MustParsePrefix("192.168.0.0/16"), 0}, parent}, 21, false},
		{"unrelated-pending", []OverlayRoute{parent, {netip.MustParsePrefix("192.168.43.0/24"), 0}}, 21, false},
		{"invalid-prefix", []OverlayRoute{{LUID: 21}}, 21, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			options := guardOptions()
			options.Applications = []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{planApp}}}
			options.OverlayRoutes = test.routes
			assertPacket(t, options, packet(planApp, "192.168.42.142", 445, 6, test.luid), test.blocked)
			assertPacket(t, options, packet(planBrowser, "192.168.42.142", 443, 17, test.luid), test.blocked)
			assertPacket(t, options, packet(planMount, "192.168.42.142", 445, 6, test.luid), false)
		})
	}
}

func TestProductionPlanDisablesCleanlyAndRejectsInvalidApplications(t *testing.T) {
	options := guardOptions()
	options.DNSProtection = false
	if rules, err := BuildProtectionPlan(options); err != nil || len(rules) != 0 {
		t.Fatalf("disabled protection installed rules: %+v, %v", rules, err)
	}
	options.Applications = []meshrule.ApplicationPolicy{{ID: "claude"}}
	if rules, err := BuildProtectionPlan(options); err == nil || len(rules) != 0 {
		t.Fatalf("invalid applications produced a replacement policy: %+v, %v", rules, err)
	}
}

func TestTrustedIPv6OverlayRoutesPreserveConflictBoundaries(t *testing.T) {
	parent := OverlayRoute{netip.MustParsePrefix("fd00:192::/64"), 21}
	child := OverlayRoute{netip.MustParsePrefix("fd00:192::/80"), 22}
	pendingHost := OverlayRoute{Prefix: netip.MustParsePrefix("fd00:192::142/128")}
	tests := []struct {
		name    string
		routes  []OverlayRoute
		trusted []OverlayRoute
		luid    uint64
		blocked bool
	}{
		{"ready-parent", []OverlayRoute{parent}, []OverlayRoute{parent}, 21, false},
		{"pending-host", []OverlayRoute{parent, pendingHost}, nil, 21, true},
		{"different-network-parent", []OverlayRoute{parent, child}, []OverlayRoute{child}, 21, true},
		{"different-network-child", []OverlayRoute{parent, child}, []OverlayRoute{child}, 22, false},
		{"pending-grandchild", []OverlayRoute{parent, child, pendingHost}, nil, 22, true},
		{"same-prefix-conflict", []OverlayRoute{parent, {parent.Prefix, 22}}, nil, 21, true},
		{"same-prefix-pending", []OverlayRoute{parent, {parent.Prefix, 0}}, nil, 21, true},
		{"pending-parent-ready-child", []OverlayRoute{{parent.Prefix, 0}, child}, []OverlayRoute{child}, 22, false},
		{"same-interface-child", []OverlayRoute{parent, {child.Prefix, 21}}, []OverlayRoute{parent, {child.Prefix, 21}}, 21, false},
		{"unrelated-pending", []OverlayRoute{parent, {Prefix: netip.MustParsePrefix("fd00:217::/64")}}, []OverlayRoute{parent}, 21, false},
		{"invalid-prefix", []OverlayRoute{{LUID: 21}}, nil, 21, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			original := slices.Clone(test.routes)
			trusted := TrustedOverlayRoutes(test.routes)
			if !slices.Equal(trusted, test.trusted) {
				t.Fatalf("trusted=%+v, want %+v", trusted, test.trusted)
			}
			if !slices.Equal(test.routes, original) {
				t.Fatal("checking route ownership mutated the complete snapshot")
			}
			if !slices.Equal(TrustedOverlayRoutes(trusted), trusted) {
				t.Fatal("the direct IPv6 guard must preserve an already checked snapshot")
			}
			options := guardOptions()
			options.Applications = []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{planApp}}}
			options.OverlayRoutes = test.routes
			assertPacket(t, options, packet(planApp, "fd00:192::142", 443, 6, test.luid), test.blocked)
			assertPacket(t, options, packet(planBrowser, "fd00:192::142", 443, 17, test.luid), test.blocked)
		})
	}
	// coreRunner caches the checked IPv6 permits. A newly pending child must
	// change that cache key, even though the parent's LUID itself did not change.
	before := TrustedOverlayRoutes([]OverlayRoute{parent})
	during := TrustedOverlayRoutes([]OverlayRoute{parent, pendingHost})
	after := TrustedOverlayRoutes([]OverlayRoute{parent})
	if slices.Equal(before, during) || !slices.Equal(before, after) {
		t.Fatal("pending child did not invalidate and then restore cached parent permissions")
	}
}
