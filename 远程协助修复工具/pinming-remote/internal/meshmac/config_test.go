package meshmac

import (
	"encoding/json"
	"pinming-remote/internal/meshrule"
	"reflect"
	"testing"
)

func TestMacNetworkParsingAndDNSRecovery(t *testing.T) {
	r := ParseRoute("  gateway: 192.168.9.1\n  interface: en0\n")
	if r.Gateway != "192.168.9.1" || r.Interface != "en0" {
		t.Fatal(r)
	}
	s := "An asterisk denotes disabled services.\n(1) USB LAN\n(Hardware Port: USB, Device: en5)\n(2) Wi-Fi\n(Hardware Port: Wi-Fi, Device: en0)"
	if ServiceForDevice(s, "en0") != "Wi-Fi" || ServiceForDevice(s, "en9") != "" {
		t.Fatal("wrong network service")
	}
	if len(ParseDNS("There aren't any DNS Servers set on Wi-Fi.")) != 0 {
		t.Fatal("automatic DNS")
	}
	if !reflect.DeepEqual(ParseDNS("192.168.9.1\n2001:4860:4860::8888\n"), []string{"192.168.9.1", "2001:4860:4860::8888"}) {
		t.Fatal("DNS parsing")
	}
	if !OwnsDNS([]string{"127.0.0.1"}) || OwnsDNS([]string{"127.0.0.1", "1.1.1.1"}) || OwnsDNS([]string{"192.168.9.1"}) {
		t.Fatal("must preserve DNS changed by user")
	}
}

func TestMacCoreModesPreserveExitBindingAndDNS(t *testing.T) {
	for _, mode := range []string{meshrule.ModeGlobal, meshrule.ModeSmart, meshrule.ModeList} {
		b, e := Config(Options{Settings: meshrule.Settings{Mode: mode, Items: []string{"google.com"}}, ExitInterface: "feth1234", DirectInterface: "en0", Controller: "127.0.0.1:19192", Secret: "test", Exclude: []string{"192.168.0.0/16"}})
		if e != nil {
			t.Fatal(mode, e)
		}
		var c map[string]any
		if e = json.Unmarshal(b, &c); e != nil {
			t.Fatal(e)
		}
		if c["tun"].(map[string]any)["device"] != Tunnel || c["dns"].(map[string]any)["listen"] != "127.0.0.1:53" || c["interface-name"] != "en0" {
			t.Fatal(mode, string(b))
		}
		p := c["proxies"].([]any)[0].(map[string]any)
		if p["interface-name"] != "feth1234" {
			t.Fatal("exit binding lost")
		}
		if mode == meshrule.ModeGlobal {
			if _, ok := c["rule-providers"]; ok {
				t.Fatal("global unexpectedly uses smart rules")
			}
		}
	}
	if _, e := Config(Options{Settings: meshrule.Settings{Mode: "smart"}, ExitInterface: "en0", DirectInterface: "en0"}); e == nil {
		t.Fatal("same interface accepted")
	}
}

// 智能分流默认必须经出口解析，国内域名与直连规则集才走国内 DNS，否则未收录的
// 国外域名会直接查询国内递归服务器而暴露所在地。
func TestMacSmartModeDNSDoesNotLeak(t *testing.T) {
	b, e := Config(Options{Settings: meshrule.Settings{Mode: meshrule.ModeSmart, Items: []string{"example.org"}},
		ExitInterface: "feth1234", DirectInterface: "en0", Controller: "127.0.0.1:19192", Secret: "test"})
	if e != nil {
		t.Fatal(e)
	}
	var c map[string]any
	if e = json.Unmarshal(b, &c); e != nil {
		t.Fatal(e)
	}
	dns := c["dns"].(map[string]any)
	exit := []any{"https://1.1.1.1/dns-query#出口", "https://8.8.8.8/dns-query#出口"}
	if !reflect.DeepEqual(dns["nameserver"], exit) {
		t.Fatal("smart default nameserver must be exit DoH:", dns["nameserver"])
	}
	policy := dns["nameserver-policy"].(map[string]any)
	domestic := []any{"223.5.5.5", "119.29.29.29"}
	for _, k := range []string{"geosite:cn", "geosite:private", "rule-set:direct", "rule-set:apple", "rule-set:icloud", "+.zero.kj1001.top"} {
		if !reflect.DeepEqual(policy[k], domestic) {
			t.Fatal(k, "must use domestic DNS:", policy[k])
		}
	}
	if _, ok := policy["geosite:geolocation-!cn"]; ok {
		t.Fatal("legacy foreign-only policy must be dropped")
	}
	if !reflect.DeepEqual(policy["+.example.org"], exit) {
		t.Fatal("user domains must resolve through exit")
	}
	if _, ok := policy["rule-set:google"]; ok {
		t.Fatal("exit rule sets must not be pinned to domestic DNS")
	}
}
