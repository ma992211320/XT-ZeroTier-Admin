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
	nets, err := parseNetworks(`[{"id":"0011223344556677","status":"ACCESS_DENIED","assignedAddresses":[]}]`)
	if err != nil || len(nets) != 1 || nets[0].Status != "ACCESS_DENIED" {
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
	adapters := []networkAdapter{{mac: "aa:bb:cc:dd:ee:01", guid: "first"}, {mac: "aa:bb:cc:dd:ee:02", guid: "second", disabled: true}}
	a, err := findNetworkAdapter("aa:bb:cc:dd:ee:02", adapters)
	if err != nil || a.guid != "second" || !a.disabled {
		t.Fatal(a, err)
	}
	if _, err = findNetworkAdapter("aa:bb:cc:dd:ee:03", adapters); err == nil {
		t.Fatal("must not fall back to a different network")
	}
	if _, err = findNetworkAdapter("aa:bb:cc:dd:ee:02", append(adapters, adapters[1])); err == nil {
		t.Fatal("ambiguous adapters must be rejected")
	}
	if _, err = findNetworkAdapter("bad';whoami", adapters); err == nil {
		t.Fatal("invalid MAC accepted")
	}
}
