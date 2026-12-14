package meshrule

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type protectedDNSConfig struct {
	DNS struct {
		Listen     string              `json:"listen"`
		Nameserver []string            `json:"nameserver"`
		Policy     map[string][]string `json:"nameserver-policy"`
	} `json:"dns"`
	TUN   map[string]any `json:"tun"`
	Rules []string       `json:"rules"`
}

func protectedConfig(t *testing.T, o Options) (protectedDNSConfig, string) {
	t.Helper()
	o.WindowsDNS, o.ExitIface, o.RuleBase = true, "ZeroTier", "https://rules.example.test"
	raw, err := Config(o)
	if err != nil {
		t.Fatal(err)
	}
	var cfg protectedDNSConfig
	if err = json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.Listen != "" || cfg.TUN["strict-route"] != true {
		t.Fatalf("DNS not owned: %s", raw)
	}
	for _, server := range cfg.DNS.Nameserver {
		if !strings.HasSuffix(server, "#"+ExitProxy) || !strings.HasPrefix(server, "https://") {
			t.Fatal(server)
		}
	}
	for key, servers := range cfg.DNS.Policy {
		for _, server := range servers {
			if !strings.HasPrefix(server, "https://") {
				t.Fatalf("plaintext resolver for %s: %s", key, server)
			}
		}
	}
	return cfg, string(raw)
}

func TestIndependentDNSKeepsTrafficRulesAndEncryptsEveryResolver(t *testing.T) {
	for _, mode := range []string{ModeSmart, ModeList, ModeGlobalDNS} {
		cfg, raw := protectedConfig(t, Options{Settings: Settings{Mode: mode, Items: []string{"example.org"}}})
		last := cfg.Rules[len(cfg.Rules)-1]
		if mode == ModeList && last != "MATCH,DIRECT" {
			t.Fatal("list split changed", last)
		}
		if mode == ModeSmart && !strings.Contains(raw, "GEOIP,CN,DIRECT") {
			t.Fatal("domestic split lost")
		}
		if mode == ModeGlobalDNS {
			if last != "MATCH,"+ExitProxy || len(cfg.DNS.Policy) != 0 || strings.Contains(raw, "223.5.5.5") {
				t.Fatalf("global mode must resolve everything through the exit: %s", raw)
			}
			continue
		}
		if !reflect.DeepEqual(cfg.DNS.Policy["+.example.org"], cfg.DNS.Nameserver) {
			t.Fatalf("listed site not resolved through the exit: %v", cfg.DNS.Policy)
		}
		if !reflect.DeepEqual(cfg.DNS.Policy["geosite:cn"], domesticDNS) || len(cfg.DNS.Policy) != 2 {
			t.Fatalf("%s: domestic list must use domestic DoH only: %v", mode, cfg.DNS.Policy)
		}
		if strings.Index(raw, `"+.example.org"`) > strings.Index(raw, `"geosite:cn"`) {
			t.Fatal("exit entries must precede the domestic list; mihomo uses the first match")
		}
	}
}

// Protected processes reach every domain through the exit, so no domestic list may
// resolve their lookups even when DNS protection is also switched on.
func TestApplicationProtectionKeepsEveryLookupOnExit(t *testing.T) {
	cfg, raw := protectedConfig(t, Options{Settings: Settings{Mode: ModeApps, Items: []string{"stale.example"}, Applications: []ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}}})
	if len(cfg.DNS.Policy) != 0 || strings.Contains(raw, "223.5.5.5") {
		t.Fatalf("application protection DNS policy: %s", raw)
	}
}
