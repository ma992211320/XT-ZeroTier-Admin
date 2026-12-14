package meshrule

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"slices"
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
	if cfg.DNS.Listen != "" || cfg.TUN["strict-route"] != !o.WindowsIPv6Guard {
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

func TestWindowsIPv6GuardOnlyChangesNativeStrictRoute(t *testing.T) {
	for _, settings := range []Settings{
		{Mode: ModeSmart},
		{Mode: ModeList, Items: []string{"example.org"}},
		{Mode: ModeGlobalDNS},
		{Mode: ModeApps, Applications: []ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}},
	} {
		_, old := protectedConfig(t, Options{Settings: settings})
		_, guarded := protectedConfig(t, Options{Settings: settings, WindowsIPv6Guard: true})
		if expected := strings.Replace(old, `"strict-route": true`, `"strict-route": false`, 1); guarded != expected {
			t.Fatalf("%s: moving strict routing to WFP changed core DNS or routing policy", settings.Mode)
		}
	}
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
		size := 2
		if mode == ModeSmart {
			size += len(domesticDirectDomains)
			for _, domain := range domesticDirectDomains {
				if !reflect.DeepEqual(cfg.DNS.Policy["+."+domain], domesticDNS) {
					t.Fatalf("%s must use domestic encrypted DNS: %v", domain, cfg.DNS.Policy)
				}
			}
		}
		if !reflect.DeepEqual(cfg.DNS.Policy["geosite:cn"], domesticDNS) || len(cfg.DNS.Policy) != size {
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

func TestGlobalDNSBootstrapAndZeroTierScopes(t *testing.T) {
	raw, err := Config(Options{
		Settings:   Settings{Mode: ModeGlobalDNS},
		WindowsDNS: true,
		ExitIface:  "Seoul",
		Exclude:    []string{"192.168.110.0/24", "fd00:53::/64"},
		ZeroTierDNS: []ZeroTierDNS{
			{Domain: "devices.corp", Interface: "Site ZeroTier", Servers: []netip.Addr{netip.MustParseAddr("192.168.110.53"), netip.MustParseAddr("fd00:53::53")}},
			{Domain: "offline.corp"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		DNS struct {
			Nameservers []string            `json:"nameserver"`
			Bootstrap   []string            `json:"default-nameserver"`
			Policy      map[string][]string `json:"nameserver-policy"`
			Filter      []string            `json:"fake-ip-filter"`
		} `json:"dns"`
		Proxies []struct {
			Interface string `json:"interface-name"`
		} `json:"proxies"`
		Rules []string `json:"rules"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.DNS.Nameservers, cfg.DNS.Bootstrap) || !strings.HasPrefix(cfg.DNS.Bootstrap[0], "https://") {
		t.Fatal(cfg.DNS)
	}
	want := []string{"udp://192.168.110.53:53#zt-dns-0", "tcp://192.168.110.53:53#zt-dns-0", "udp://[fd00:53::53]:53#zt-dns-0", "tcp://[fd00:53::53]:53#zt-dns-0"}
	if !reflect.DeepEqual(cfg.DNS.Policy["+.devices.corp"], want) ||
		!reflect.DeepEqual(cfg.DNS.Policy["+.offline.corp"], []string{"rcode://server_failure"}) ||
		len(cfg.DNS.Policy) != 2 || cfg.Proxies[0].Interface != "Seoul" || cfg.Proxies[1].Interface != "Site ZeroTier" {
		t.Fatal(string(raw))
	}
	if !slices.Contains(cfg.DNS.Filter, "+.devices.corp") || !slices.Contains(cfg.Rules, "IP-CIDR6,fd00:53::/64,DIRECT,no-resolve") ||
		!slices.Contains(cfg.Rules, "IP-CIDR,192.168.110.0/24,DIRECT,no-resolve") {
		t.Fatal(string(raw))
	}
}

func TestRegionalExitIsExclusiveAndRetainsZeroTierDNS(t *testing.T) {
	for _, mode := range []string{ModeGlobalDNS, ModeSmart, ModeList} {
		for _, gateway := range []string{"192.168.43.99", "192.168.42.99"} {
			ep := netip.MustParseAddrPort(gateway + ":5354")
			raw, err := Config(Options{
				Settings:   Settings{Mode: mode, Items: []string{"example.org"}},
				WindowsDNS: true, RegionalDNS: ep, ExitIface: "Seoul", RuleBase: "https://rules.example.test",
				Exclude:     []string{"192.168.110.0/24"},
				ZeroTierDNS: []ZeroTierDNS{{Domain: "devices.corp", Interface: "Devices", Servers: []netip.Addr{netip.MustParseAddr("192.168.110.53")}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				DNS struct {
					Nameservers []string            `json:"nameserver"`
					Bootstrap   []string            `json:"default-nameserver"`
					Fallback    []string            `json:"fallback"`
					Policy      map[string][]string `json:"nameserver-policy"`
				} `json:"dns"`
				Rules []string `json:"rules"`
			}
			if err = json.Unmarshal(raw, &cfg); err != nil {
				t.Fatal(err)
			}
			want := []string{"tcp://" + ep.String() + "#" + ExitProxy}
			if !reflect.DeepEqual(cfg.DNS.Nameservers, want) || !reflect.DeepEqual(cfg.DNS.Bootstrap, want) || len(cfg.DNS.Fallback) != 0 || len(cfg.DNS.Policy) != 1 {
				t.Fatalf("%s: regional resolver is not exclusive: %+v", mode, cfg.DNS)
			}
			if !slices.Contains(cfg.DNS.Policy["+.devices.corp"], "tcp://192.168.110.53:53#zt-dns-0") ||
				!slices.Contains(cfg.Rules, "IP-CIDR,192.168.110.0/24,DIRECT,no-resolve") {
				t.Fatal(string(raw))
			}
		}
	}
}
