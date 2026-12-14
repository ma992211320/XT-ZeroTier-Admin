package main

import (
	"reflect"
	"slices"
	"testing"
)

func TestNetworkMoonStatus(t *testing.T) {
	networks := []networkItem{
		{ID: "AABBCCDD0244E6A9"}, {ID: "aabbccdd02d2e5cc"},
		{ID: "aabbccdd01987427"}, {ID: "acd4321faa000000"},
		{ID: "abcdef1234000000"}, {ID: "aabbccdd03000000"}, {ID: "invalid"},
	}
	calls := []string{}
	moons := `[
		{"id":"000000aabbccdd02","waiting":false,"roots":[{"identity":"1122334455:0:signed"},{"identity":"aabbccdd02:0:signed"}]},
		{"id":"000000aabbccdd01","waiting":false,"roots":[{"identity":"aabbccdd01:0:signed"}]},
		{"id":"000000acd4321faa","waiting":true,"roots":[]}
	]`
	peers := `[
		{"address":"1122334455","paths":[{"active":true,"expired":false,"lastReceive":1234}]},
		{"address":"aabbccdd01","paths":[{"active":true,"expired":true,"lastReceive":1200},{"active":true,"lastReceive":0}]},
		{"address":"abcdef1234","paths":[{"active":true,"lastReceive":1440}]}
	]`
	cli := func(args ...string) string {
		if len(args) != 2 || args[0] != "-j" {
			t.Fatalf("unexpected CLI args: %v", args)
		}
		calls = append(calls, args[1])
		switch args[1] {
		case "listmoons":
			return moons
		case "listpeers":
			return peers
		default:
			t.Fatalf("unexpected CLI args: %v", args)
			return ""
		}
	}
	want := map[string]string{
		"aabbccdd02": "normal", "aabbccdd01": "unreachable",
		"acd4321faa": "joining", "abcdef1234": "not_joined", "aabbccdd03": "local",
	}
	if got := readNetworkMoons(networks, "aabbccdd03", cli); !reflect.DeepEqual(got, want) {
		t.Fatalf("moon statuses = %v, want %v", got, want)
	}
	if !slices.Equal(calls, []string{"listmoons", "listpeers"}) {
		t.Fatalf("shared Moon should be read once: %v", calls)
	}
	peers = "CLI error"
	if got := readNetworkMoons(networks, "aabbccdd03", cli)["aabbccdd02"]; got != "joined_unknown" {
		t.Fatalf("peer read failure conflated with disconnected: %s", got)
	}
	moons = "null"
	calls = nil
	if got := readNetworkMoons(networks, "aabbccdd03", cli)["aabbccdd02"]; got != "unknown" || len(calls) != 1 {
		t.Fatalf("Moon read failure conflated with not joined: %s, calls %v", got, calls)
	}
}

func TestOrbitNetworkMoonOnlyForJoinedNetwork(t *testing.T) {
	calls := [][]string{}
	cli := func(args ...string) string {
		calls = append(calls, args)
		if slices.Equal(args, []string{"-j", "listnetworks"}) {
			return `[{"id":"aabbccdd0244e6a9"}]`
		}
		return "200 orbit OK"
	}
	if err := orbitNetworkMoon("AABBCCDD0244E6A9", cli); err != nil ||
		!reflect.DeepEqual(calls, [][]string{{"-j", "listnetworks"}, {"orbit", "aabbccdd02", "aabbccdd02"}}) {
		t.Fatalf("join error %v; commands %v", err, calls)
	}
	calls = nil
	if err := orbitNetworkMoon("aabbccdd02d2e5cc", cli); err == nil || len(calls) != 1 {
		t.Fatalf("network not present should be rejected; error %v; commands %v", err, calls)
	}
	calls = nil
	if err := orbitNetworkMoon("aabbccdd02 & test", cli); err == nil || len(calls) != 0 {
		t.Fatalf("invalid network should be rejected before CLI; error %v; commands %v", err, calls)
	}
}
