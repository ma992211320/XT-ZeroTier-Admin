package main

import "testing"

func TestNetworkInputAndParse(t *testing.T) {
	for _, id := range []string{"", "00112233445566", "0011223344556677 & whoami", "gg11223344556677"} {
		if validNetworkID(id) {
			t.Fatalf("accepted unsafe id %q", id)
		}
	}
	if !validNetworkID("001122334455aAbB") {
		t.Fatal("valid id rejected")
	}
	nets, err := parseNetworks(`[{"id":"0011223344556677","status":"ACCESS_DENIED","assignedAddresses":[],"portDeviceName":"ethernet_2"}]`)
	if err != nil || len(nets) != 1 || nets[0].Status != "ACCESS_DENIED" || nets[0].PortDeviceName != "ethernet_2" {
		t.Fatal(nets, err)
	}
	if _, err = parseNetworks("missing authtoken.secret"); err == nil {
		t.Fatal("CLI failure accepted as empty network list")
	}
	if nets, err = parseNetworks("null"); err != nil || nets == nil {
		t.Fatal("empty response must be non-nil array")
	}
}
func TestCatalogCacheIdentity(t *testing.T) {
	if catalogPathFor("token-a") == catalogPathFor("token-b") || catalogPathFor("") == catalogPathFor("token-a") {
		t.Fatal("catalog cache leaks across accounts")
	}
}

func TestPauseSelectsOnlyExactNetworkAdapter(t *testing.T) {
	adapters := []networkAdapter{
		{mac: "aa:bb:cc:dd:ee:01", guid: "first", deviceName: "ethernet_1"},
		{mac: "aa:bb:cc:dd:ee:02", guid: "second", deviceName: "ethernet_2", disabled: true},
	}
	a, err := findNetworkAdapter("aa:bb:cc:dd:ee:02", "", adapters)
	if err != nil || a.guid != "second" || !a.disabled {
		t.Fatal(a, err)
	}
	if _, err = findNetworkAdapter("aa:bb:cc:dd:ee:03", "", adapters); err == nil {
		t.Fatal("must not fall back to a different network")
	}
	if _, err = findNetworkAdapter("bad';whoami", "", adapters); err == nil {
		t.Fatal("invalid MAC accepted")
	}
	adapters = append(adapters, networkAdapter{mac: "aa:bb:cc:dd:ee:02", guid: "stale", deviceName: "ethernet_3"})
	if _, err = findNetworkAdapter("aa:bb:cc:dd:ee:02", "", adapters); err == nil {
		t.Fatal("ambiguous adapters must be rejected")
	}
	a, err = findNetworkAdapter("aa:bb:cc:dd:ee:02", "Ethernet_2", adapters)
	if err != nil || a.guid != "second" {
		t.Fatalf("native port name did not resolve duplicate MAC: %+v, %v", a, err)
	}
	if _, err = findNetworkAdapter("aa:bb:cc:dd:ee:01", "ethernet_2", adapters); err == nil {
		t.Fatal("MAC and native port name must match the same adapter")
	}
	if _, err = findNetworkAdapter("aa:bb:cc:dd:ee:02", "ethernet_2", append(adapters, adapters[1])); err == nil {
		t.Fatal("duplicate MAC and port name must be rejected")
	}
}
