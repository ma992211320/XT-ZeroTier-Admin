package meshroute

import (
	"net/netip"
	"reflect"
	"testing"
)

func TestZeroTierManagedNetworkScopes(t *testing.T) {
	got, err := ParseZeroTierNetworks(`[
	  {"nwid":"aabbccdd02d2e5cc","status":"OK","portDeviceName":"ethernet_32777",
	   "allowManaged":true,"allowDNS":true,
	   "assignedAddresses":["192.168.42.242/24","fd00:53::42/64"],
	   "routes":[{"target":"192.168.110.0/24","via":"192.168.42.151"},{"target":"0.0.0.0/0"},
	             {"target":"8.8.8.0/24"},{"target":"192.168.42.0/24"}],
	   "dns":{"domain":" Devices.Corp. ","servers":["192.168.110.53","fd00:53::53","127.0.0.1","::ffff:127.0.0.1","bad"]}},
	  {"nwid":"aabbccdd0244e6a9","status":"PORT_ERROR","allowManaged":true,"allowGlobal":true,
	   "routes":[{"target":"198.51.100.0/24"},{"target":"128.0.0.0/1"},{"target":"::/0"}],
	   "dns":{"domain":"off.corp","servers":["198.51.100.53"]}},
	  {"nwid":"aabbccdd02000001","status":"ACCESS_DENIED","allowManaged":true,
	   "assignedAddresses":["192.168.5.2/24"]}
	]`)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	pending, ready := got[0], got[1]
	if pending.Ready || pending.DNSDomain != "" || !reflect.DeepEqual(pending.Prefixes, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}) {
		t.Fatalf("pending/global routes: %+v", pending)
	}
	want := []netip.Prefix{netip.MustParsePrefix("192.168.42.0/24"), netip.MustParsePrefix("fd00:53::/64"), netip.MustParsePrefix("192.168.110.0/24")}
	if !ready.Ready || ready.DNSDomain != "devices.corp" || !reflect.DeepEqual(ready.Prefixes, want) || len(ready.DNSServers) != 2 {
		t.Fatalf("authorized routes and DNS: %+v", ready)
	}
	for _, invalid := range []string{".", "com", "co.uk", "invalid", "bad..corp", "*.corp"} {
		if suffix := dnsSuffix(invalid); suffix != "" {
			t.Fatalf("broad or invalid DNS suffix: %q", suffix)
		}
	}
	if _, err := ParseZeroTierNetworks("access error"); err == nil {
		t.Fatal("a failed snapshot cannot clear the known network list")
	}
}
