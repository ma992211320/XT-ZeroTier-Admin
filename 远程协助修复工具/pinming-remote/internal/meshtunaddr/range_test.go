package meshtunaddr

import (
	"errors"
	"net/netip"
	"testing"
)

func TestSelectAvoidsOccupiedDefaultAndHiddenAdapters(t *testing.T) {
	occupied := []netip.Prefix{netip.MustParsePrefix("198.18.0.1/30"), netip.MustParsePrefix("198.19.16.1/32"), netip.MustParsePrefix("198.19.32.0/20")}
	selected, err := Select(occupied, nil)
	if err != nil || selected != "198.19.48.1/20" {
		t.Fatal(selected, err)
	}
	for _, used := range occupied {
		if netip.MustParsePrefix(selected).Overlaps(used) {
			t.Fatal("address collision", selected, used)
		}
	}
}

func TestSelectAvoidsBroadSpecificRouteAndRetainsFourThousandAddresses(t *testing.T) {
	selected, err := Select([]netip.Prefix{netip.MustParsePrefix("198.19.0.0/16")}, nil)
	if err != nil || selected != "198.18.16.1/20" {
		t.Fatal(selected, err)
	}
	prefix := netip.MustParsePrefix(selected)
	if prefix.Bits() != 20 || !benchmark.Contains(prefix.Addr()) {
		t.Fatal(selected)
	}
}

func TestExhaustionOrInvalidInventoryNeverChoosesAnUnverifiedPool(t *testing.T) {
	for _, occupied := range [][]netip.Prefix{{benchmark}, {{}}} {
		if selected, err := Select(occupied, nil); err == nil || selected != "" {
			t.Fatal(selected, err)
		}
	}
	rejected := map[string]bool{}
	for _, candidate := range Candidates() {
		rejected[candidate] = true
	}
	if selected, err := Select(nil, rejected); err == nil || selected != "" {
		t.Fatal(selected, err)
	}
}

func TestCollisionRetryOnlyMatchesIPv4Assignment(t *testing.T) {
	for _, text := range []string{"configure tun interface: set ipv4 address: The object already exists.", "set ipv4 address: 对象已存在。"} {
		if !IsAddressCollision(errors.New(text)) {
			t.Fatal(text)
		}
	}
	for _, text := range []string{"set ipv4 address: Access is denied.", "set route: The object already exists.", "Start DNS server error", "driver unavailable"} {
		if IsAddressCollision(errors.New(text)) {
			t.Fatal(text)
		}
	}
	if IsAddressCollision(nil) {
		t.Fatal("nil classified as collision")
	}
}

func TestRejectedPoolIsSkippedAndAllCandidatesAreReserved(t *testing.T) {
	selected, err := Select(nil, map[string]bool{Candidates()[0]: true})
	if err != nil || selected != Candidates()[1] {
		t.Fatal(selected, err)
	}
	seen := map[string]bool{}
	for _, candidate := range Candidates() {
		if Validate(candidate) != nil || seen[candidate] {
			t.Fatal(candidate)
		}
		seen[candidate] = true
	}
	if len(seen) != 32 {
		t.Fatal(len(seen))
	}
	if Validate("192.168.1.1/20") == nil {
		t.Fatal("private LAN pool accepted")
	}
}

func TestDNSPeerBelongsToWhitelistedTUNPool(t *testing.T) {
	for _, pool := range Candidates() {
		peer, err := DNSPeer(pool)
		if err != nil || !IsDNSPeer(peer) {
			t.Fatal(pool, peer, err)
		}
	}
	for _, bad := range []string{"127.0.0.1", "8.8.8.8", "198.19.16.1", "198.19.16.3", "198.19.17.2"} {
		if IsDNSPeer(bad) {
			t.Fatal(bad)
		}
	}
}
