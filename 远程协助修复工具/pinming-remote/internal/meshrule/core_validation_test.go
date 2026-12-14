package meshrule

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/net/dns/dnsmessage"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// installedCoreHome mirrors prepareCoreHome so the core never fetches geodata or
// rule-sets during a test.
func installedCoreHome(t *testing.T) string {
	t.Helper()
	src := os.Getenv("XT_POLICY_CORE_DATA")
	if src == "" {
		src = filepath.Join("..", "..", "installer", "redist", "meshcore")
	}
	dir := t.TempDir()
	copyFile := func(from, to string) {
		b, err := os.ReadFile(from)
		if err != nil {
			t.Fatalf("bundled core data missing (set XT_POLICY_CORE_DATA): %v", err)
		}
		if err = os.WriteFile(to, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(filepath.Join(src, "Country.mmdb"), filepath.Join(dir, "Country.mmdb"))
	copyFile(filepath.Join(src, "geosite.dat"), filepath.Join(dir, "geosite.dat"))
	if err := os.Mkdir(filepath.Join(dir, "ruleset"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, rs := range RuleSets {
		copyFile(filepath.Join(src, "ruleset", rs.Name+".txt"), filepath.Join(dir, "ruleset", rs.Name+".yaml"))
	}
	return dir
}

// Optional parser check using the actual bundled core (or a wrapper running it).
// This checks accepted configuration syntax, not Windows routing or WFP behavior.
func TestApplicationConfigWithInstalledCore(t *testing.T) {
	validator := os.Getenv("XT_POLICY_CORE_VALIDATOR")
	if validator == "" {
		t.Skip("set XT_POLICY_CORE_VALIDATOR to a core -t wrapper")
	}
	raw, err := Config(Options{FakeIPRange: "198.19.16.1/20", Settings: Settings{Mode: ModeApps, Applications: []ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}, {ID: "codex", Paths: []string{`C:\Tools\codex.exe`}}}}, WindowsDNS: true, ExitIface: "ZeroTier", Controller: "127.0.0.1:19190", Secret: "parser-test-only"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(validator, "-t", "-d", dir, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("bundled core rejected config: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

func TestIndependentDNSConfigWithInstalledCore(t *testing.T) {
	validator := os.Getenv("XT_POLICY_CORE_VALIDATOR")
	if validator == "" {
		t.Skip("bundled core validator not configured")
	}
	raw, err := Config(Options{Settings: Settings{Mode: ModeGlobalDNS}, WindowsDNS: true, FakeIPRange: "198.19.32.1/20", ExitIface: "ZeroTier", Controller: "127.0.0.1:19191", Secret: "parser-test-only"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(validator, "-t", "-d", dir, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("standalone DNS config rejected: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

// Exercise the bundled core's real resolver with OS listening disabled and TUN
// disabled for build safety. Its internal resolver remains usable by TUN's DNS
// hijack handlers; no global routes, adapters or DNS settings are changed here.
func TestBundledInternalDNSWorksWithoutBindingHostDNSPort(t *testing.T) {
	validator := os.Getenv("XT_POLICY_CORE_VALIDATOR")
	if validator == "" {
		t.Skip("bundled core not configured")
	}
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, peer, e := udp.ReadFrom(buf)
			if e != nil {
				return
			}
			var query dnsmessage.Message
			if query.Unpack(buf[:n]) != nil {
				continue
			}
			reply := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, RecursionAvailable: true, RCode: dnsmessage.RCodeNameError}, Questions: query.Questions}
			wire, _ := reply.Pack()
			udp.WriteTo(wire, peer)
		}
	}()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	controller := listener.Addr().String()
	listener.Close()
	raw, err := Config(Options{Settings: Settings{Mode: ModeGlobalDNS}, WindowsDNS: true, FakeIPRange: "198.19.32.1/20", ExitIface: "ZeroTier", Controller: controller, Secret: "internal-dns-test-only"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	json.Unmarshal(raw, &cfg)
	cfg["tun"].(map[string]any)["enable"] = false
	dns := cfg["dns"].(map[string]any)
	if dns["listen"] != "" {
		t.Fatal("host DNS bind still requested")
	}
	dns["nameserver"] = []string{udp.LocalAddr().String()}
	dns["default-nameserver"] = []string{"1.1.1.1"}
	raw, _ = json.Marshal(cfg)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, raw, 0600)
	log, err := os.Create(filepath.Join(dir, "core.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, validator, "-d", dir, "-f", path)
	cmd.Stdout, cmd.Stderr = log, log
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	client := &http.Client{Timeout: 500 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	var last error
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+controller+"/dns/query?name=probe.xt-dns-probe.invalid&type=A", nil)
		req.Header.Set("Authorization", "Bearer internal-dns-test-only")
		resp, e := client.Do(req)
		if e == nil {
			var answer struct{ Status int }
			e = json.NewDecoder(resp.Body).Decode(&answer)
			resp.Body.Close()
			if e == nil && answer.Status == 3 {
				return
			}
			last = fmt.Errorf("unexpected DNS status: %d (%v)", answer.Status, e)
		} else {
			last = e
		}
		time.Sleep(50 * time.Millisecond)
	}
	output, _ := os.ReadFile(filepath.Join(dir, "core.log"))
	t.Fatalf("internal DNS failed without OS listener: %v\n%s", last, output)
}

// markerDNS answers every A query with ip, identifying which upstream the core chose.
func markerDNS(t *testing.T, ip [4]byte) string {
	t.Helper()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { udp.Close() })
	go func() {
		buf := make([]byte, 65535)
		for {
			n, peer, e := udp.ReadFrom(buf)
			if e != nil {
				return
			}
			var query dnsmessage.Message
			if query.Unpack(buf[:n]) != nil || len(query.Questions) != 1 {
				continue
			}
			reply := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, RecursionAvailable: true}, Questions: query.Questions}
			if q := query.Questions[0]; q.Type == dnsmessage.TypeA {
				reply.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60}, Body: &dnsmessage.AResource{A: ip}}}
			}
			wire, _ := reply.Pack()
			udp.WriteTo(wire, peer)
		}
	}()
	return udp.LocalAddr().String()
}

// Run the bundled core's real nameserver-policy matcher against the bundled
// geosite.dat and rule-sets. Upstreams are replaced by local markers; the exit
// marker is still dialed through the exit proxy. TUN stays disabled.
func TestBundledCoreResolvesOnlyDomesticListsDomestically(t *testing.T) {
	validator := os.Getenv("XT_POLICY_CORE_VALIDATOR")
	if validator == "" {
		t.Skip("bundled core not configured")
	}
	exitMarker, domesticMarker := markerDNS(t, [4]byte{10, 53, 0, 1}), markerDNS(t, [4]byte{10, 53, 0, 2})
	internalMarker := markerDNS(t, [4]byte{192, 168, 110, 125})
	cases := map[string]map[string]string{
		ModeSmart: {
			"www.taobao.com": "10.53.0.2", "img.alicdn.com": "10.53.0.2", "www.bilibili.com": "10.53.0.1",
			"claude.ai": "10.53.0.1", "a1b2.dp.proxypurity.com": "10.53.0.1", "unlisted.example": "10.53.0.1",
			"openapi.qcc.com": "10.53.0.2", "api.qichacha.com": "10.53.0.2",
			"www.juhe.cn": "10.53.0.2", "apis.juhe.cn": "10.53.0.2", "v.juhe.cn": "10.53.0.2",
			"test.v.qcc.com": "10.53.0.1",
		},
		ModeList:      {"www.baidu.com": "10.53.0.2", "www.bilibili.com": "10.53.0.1", "a1b2.dp.proxypurity.com": "10.53.0.1"},
		ModeGlobalDNS: {"www.baidu.com": "10.53.0.1", "camera.devices.corp": "192.168.110.125", "camera.offline.corp": "SERVFAIL"},
	}
	for mode, want := range cases {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		controller := listener.Addr().String()
		listener.Close()
		options := Options{Settings: Settings{Mode: mode, Items: []string{"bilibili.com"}}, WindowsDNS: true, FakeIPRange: "198.19.32.1/20", ExitIface: "ZeroTier", Controller: controller, Secret: "dns-policy-test-only", RuleBase: "https://rules.example.test"}
		if mode == ModeSmart {
			options.Items = append(options.Items, "v.qcc.com")
		}
		if mode == ModeGlobalDNS {
			options.ZeroTierDNS = []ZeroTierDNS{
				{Domain: "devices.corp", Interface: "Site ZeroTier", Servers: []netip.Addr{netip.MustParseAddr("192.168.110.53")}},
				{Domain: "offline.corp"},
			}
		}
		raw, err := Config(options)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		json.Unmarshal(raw, &cfg)
		cfg["tun"].(map[string]any)["enable"] = false
		cfg["geo-auto-update"] = false
		for _, proxy := range cfg["proxies"].([]any) {
			delete(proxy.(map[string]any), "interface-name")
		}
		marker := func(servers []any) []string {
			if servers[0].(string) == domesticDNS[0] {
				return []string{domesticMarker}
			}
			return []string{exitMarker + "#" + ExitProxy}
		}
		dns := cfg["dns"].(map[string]any)
		dns["nameserver"] = marker(dns["nameserver"].([]any))
		for key, servers := range dns["nameserver-policy"].(map[string]any) {
			switch key {
			case "+.devices.corp":
				dns["nameserver-policy"].(map[string]any)[key] = []string{internalMarker + "#zt-dns-0"}
			case "+.offline.corp":
				// Verify the actual bundled core's failure response without fallback.
			default:
				dns["nameserver-policy"].(map[string]any)[key] = marker(servers.([]any))
			}
		}
		raw, _ = json.Marshal(cfg)
		dir := installedCoreHome(t)
		path := filepath.Join(dir, "config.json")
		os.WriteFile(path, raw, 0600)
		log, err := os.Create(filepath.Join(dir, "core.log"))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, validator, "-d", dir, "-f", path)
		cmd.Stdout, cmd.Stderr = log, log
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
		for name, expected := range want {
			var got string
			for ctx.Err() == nil && got != expected {
				req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+controller+"/dns/query?name="+name+"&type=A", nil)
				req.Header.Set("Authorization", "Bearer dns-policy-test-only")
				if resp, e := client.Do(req); e == nil {
					var answer struct {
						Status int
						Answer []struct{ Data string }
					}
					if json.NewDecoder(resp.Body).Decode(&answer) == nil {
						if len(answer.Answer) == 1 {
							got = answer.Answer[0].Data
						} else if answer.Status == int(dnsmessage.RCodeServerFailure) {
							got = "SERVFAIL"
						}
					}
					resp.Body.Close()
					if got != "" && got != expected {
						break
					}
				}
				time.Sleep(50 * time.Millisecond)
			}
			if got != expected {
				output, _ := os.ReadFile(filepath.Join(dir, "core.log"))
				cancel()
				cmd.Wait()
				t.Fatalf("%s: %s resolved by %q, want %s\n%s", mode, name, got, expected, output)
			}
		}
		client.CloseIdleConnections()
		cancel()
		cmd.Wait()
		log.Close()
	}
}
