package main

import (
	"encoding/json"
	"net"
	"reflect"
	"testing"

	"pinming-projects/internal/winsys"
)

func TestStorageHostNetworkOnlyReportsZeroTierAddresses(t *testing.T) {
	adapters := []winsys.ZTAddr{
		{Iface: "ZeroTier One [a]", IP: net.ParseIP("192.168.42.41"), CIDR: "192.168.42.0/24"},
		{Iface: "ZeroTier One [b]", IP: net.ParseIP("10.42.0.7")},
		{Iface: "ZeroTier One [a]", IP: net.ParseIP("192.168.42.41")},
		{Iface: "Ethernet", IP: net.ParseIP("192.168.3.250")},
		{Iface: "ZeroTier One [bad]", IP: net.ParseIP("127.0.0.1")},
		{Iface: "ZeroTier One [bad]", IP: net.ParseIP("169.254.2.3")},
		{Iface: "ZeroTier One [bad]", IP: net.ParseIP("0.0.0.0")},
		{Iface: "ZeroTier One [bad]", IP: net.ParseIP("224.0.0.1")},
		{Iface: "ZeroTier One [bad]", IP: net.ParseIP("255.255.255.255")},
		{Iface: "ZeroTier One [bad]", IP: net.ParseIP("::1")},
		{Iface: "ZeroTier One [bad]"},
	}
	got := storageHostNetwork(adapters)["zerotier_ips"]
	if !reflect.DeepEqual(got, []string{"10.42.0.7", "192.168.42.41"}) {
		t.Fatalf("expected only deduplicated ZeroTier host IPs, got %#v", got)
	}
	changed := storageHostNetwork([]winsys.ZTAddr{{Iface: "ZeroTier One [a]", IP: net.ParseIP("192.168.42.139")}})
	if !reflect.DeepEqual(changed["zerotier_ips"], []string{"192.168.42.139"}) {
		t.Fatalf("address change was not reflected: %#v", changed)
	}
}

func TestStorageHostNetworkClearsRemovedAdaptersAndBoundsPayload(t *testing.T) {
	data, err := json.Marshal(storageHostNetwork(nil))
	if err != nil || string(data) != `{"zerotier_ips":[]}` {
		t.Fatalf("no adapter must send an explicit empty list: %s, %v", data, err)
	}
	var adapters []winsys.ZTAddr
	for i := 1; i <= 20; i++ {
		adapters = append(adapters, winsys.ZTAddr{Iface: "ZeroTier One [a]", IP: net.IPv4(10, 42, 0, byte(i))})
	}
	if ips := storageHostNetwork(adapters)["zerotier_ips"].([]string); len(ips) != 16 {
		t.Fatalf("expected at most 16 addresses, got %d", len(ips))
	}
}
