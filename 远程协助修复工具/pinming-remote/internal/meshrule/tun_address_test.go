package meshrule

import (
	"encoding/json"
	"testing"
)

func TestSelectedPoolControlsDNSRangeWithoutUnsupportedTunInet4Field(t *testing.T) {
	for _, mode := range []string{ModeApps, ModeSmart, ModeList} {
		o := Options{FakeIPRange: "198.19.16.1/20", WindowsDNS: true, ExitIface: "zt", RuleBase: "https://example.invalid/rules", Settings: Settings{Mode: mode, Items: []string{"claude.ai"}, Applications: []ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}}}
		raw, err := Config(o)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err = json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg["dns"].(map[string]any)["fake-ip-range"] != o.FakeIPRange {
			t.Fatal("selected TUN pool not applied", string(raw))
		}
		if _, exists := cfg["tun"].(map[string]any)["inet4-address"]; exists {
			t.Fatal("bundled core ignores raw tun.inet4-address; must use DNS range")
		}
	}
}

func TestCustomPoolCannotUseRealOrPrivateNetworkSpace(t *testing.T) {
	for _, pool := range []string{"1.1.1.1/20", "192.168.42.1/20", "invalid"} {
		if _, err := Config(Options{FakeIPRange: pool, ExitIface: "zt", Settings: Settings{Mode: ModeSmart}}); err == nil {
			t.Fatal(pool)
		}
	}
}
