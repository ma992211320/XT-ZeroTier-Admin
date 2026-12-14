package meshrule

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestApplicationPolicyOwnsProcessAndDNSBeforeDirectRules(t *testing.T) {
	apps := []ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}, {ID: "codex", Paths: []string{`C:\Tools\codex.exe`}}}
	raw, err := Config(Options{Settings: Settings{Mode: ModeApps, Applications: apps}, ExitIface: "zt0", Exclude: []string{"192.168.0.0/16"}})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	rules := cfg["rules"].([]any)
	index := func(want string) int {
		for i, r := range rules {
			if r == want {
				return i
			}
		}
		t.Fatalf("missing %s", want)
		return -1
	}
	private := index("IP-CIDR,192.168.0.0/16,DIRECT,no-resolve")
	for _, want := range []string{`PROCESS-PATH,C:\Tools\claude.exe,出口`, `PROCESS-PATH,C:\Tools\codex.exe,出口`, "DOMAIN-SUFFIX,anthropic.com,出口", "DOMAIN-SUFFIX,openai.com,出口"} {
		if index(want) >= private {
			t.Errorf("%s shadowed by direct rule", want)
		}
	}
	if rules[len(rules)-1] != "MATCH,DIRECT" {
		t.Fatal("ordinary traffic should remain direct")
	}
	tun := cfg["tun"].(map[string]any)
	if tun["strict-route"] != true {
		t.Fatal("strict route must be enabled")
	}
	if len(tun["dns-hijack"].([]any)) != 2 {
		t.Fatal("TCP and UDP DNS must both be intercepted")
	}
	dns := cfg["dns"].(map[string]any)
	if dns["ipv6"] != false {
		t.Fatal("v1 exit is IPv4-only")
	}
	for _, resolver := range dns["nameserver"].([]any) {
		if !strings.HasSuffix(resolver.(string), "#出口") || !strings.HasPrefix(resolver.(string), "https://") {
			t.Fatal("DNS bypass", resolver)
		}
	}
	if len(dns["nameserver-policy"].(map[string]any)) != 0 {
		t.Fatal("no system DNS exception may override exit resolvers")
	}
}

func TestApplicationPolicyRejectsIncompleteAndInjectedPaths(t *testing.T) {
	for _, p := range []ApplicationPolicy{
		{ID: "other", Paths: []string{`C:\Tools\test.exe`}},
		{ID: "claude"},
		{ID: "codex", Paths: []string{`codex.exe`}},
		{ID: "codex", Paths: []string{"C:\\bad.exe\nMATCH,DIRECT"}},
		{ID: "codex", Paths: []string{`C:\Tools\x.exe,DIRECT`}},
		{ID: "codex", Paths: []string{`C:\Tools\XTMeshCore.exe`}},
	} {
		if err := ValidateApplications([]ApplicationPolicy{p}); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	if _, err := Config(Options{Settings: Settings{Mode: ModeApps}, ExitIface: "zt0"}); err == nil {
		t.Fatal("empty app mode accepted")
	}
}

func TestWindowsDNSUsesOwnedLocalListenerAndRealProbe(t *testing.T) {
	raw, e := Config(Options{WindowsDNS: true, Settings: Settings{Mode: ModeApps, Applications: []ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}}, ExitIface: "zt", SelfDomain: "zero.kj1001.top", SystemDNS: []string{"192.168.1.1"}})
	if e != nil {
		t.Fatal(e)
	}
	var cfg map[string]any
	json.Unmarshal(raw, &cfg)
	dns := cfg["dns"].(map[string]any)
	if dns["listen"] != "" {
		t.Fatal("system DNS cannot use nonstandard port", dns)
	}
	filters := dns["fake-ip-filter"].([]any)
	found := map[string]bool{}
	for _, f := range filters {
		found[f.(string)] = true
	}
	for _, name := range []string{"+.xt-dns-probe.invalid", "+.zerotier.com", "zero.kj1001.top"} {
		if !found[name] {
			t.Fatal("missing real resolution exception", name)
		}
	}
	if strings.Contains(string(raw), "DST-PORT,9993,DIRECT") {
		t.Fatal("generic port bypass shadows protected processes")
	}
	if strings.Contains(string(raw), "192.168.1.1") {
		t.Fatal("router DNS leaked into strict resolver config")
	}
}
