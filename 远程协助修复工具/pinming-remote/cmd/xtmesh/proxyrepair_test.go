package main

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pinming-remote/internal/meshagent"
)

func TestRepairRequiresActiveExitAndOwnedLoopbackSocket(t *testing.T) {
	p := &linuxPlatform{legacy: &coreRunner{}}
	if err := p.ensureLegacy(meshagent.Status{}); err == nil || p.legacy.running() {
		t.Fatal("repair without active exit accepted")
	}
	root := t.TempDir()
	base := filepath.Join(root, "123")
	if err := os.MkdirAll(filepath.Join(base, "net"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[123456]", filepath.Join(base, "fd", "7")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		addr, state, inode string
		want               bool
	}{
		{"0100007F:1ED2", "0A", "123456", true},
		{"00000000:1ED2", "0A", "123456", false},
		{"0100007F:1ED3", "0A", "123456", false},
		{"0100007F:1ED2", "01", "123456", false},
		{"0100007F:1ED2", "0A", "999999", false},
	} {
		row := "0: " + tc.addr + " 00000000:0000 " + tc.state + " 00000000:00000000 00:00000000 00000000 0 0 " + tc.inode + " 1\n"
		if err := os.WriteFile(filepath.Join(base, "net", "tcp"), []byte(row), 0600); err != nil {
			t.Fatal(err)
		}
		if got := ownsLegacyListenerAt(root, 123); got != tc.want {
			t.Fatalf("socket ownership check for %+v: %v", tc, got)
		}
	}
}

func TestProxyEnvironmentRedactsSecretsAndRecognizesLegacy(t *testing.T) {
	vars, legacy := proxyEnv([]byte("HTTP_PROXY=http://127.0.0.1:7890\x00HTTPS_PROXY=http://user:password@proxy.example:8080/private?token=secret\x00ANTHROPIC_API_KEY=api-secret\x00unrelated=secret\x00"))
	text := strings.Join(vars, "\n")
	if !legacy || len(vars) != 2 || !strings.Contains(text, "proxy.example:8080") {
		t.Fatalf("unexpected proxy detection: %v %v", vars, legacy)
	}
	for _, secret := range []string{"user:", "password", "private", "token", "api-secret", "unrelated"} {
		if strings.Contains(text, secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
	for _, value := range []string{"http://remote.example:7890", "https://127.0.0.1:7890", "http://127.0.0.1:7891", "http://user:pass@127.0.0.1:7890", "invalid%"} {
		_, legacy := proxyEnv([]byte("HTTPS_PROXY=" + value))
		if legacy {
			t.Fatalf("unsupported proxy classified repairable: %s", value)
		}
	}
	for _, value := range []string{"http://localhost:7890", "socks5://127.0.0.1:7890", "socks5h://127.0.0.1:7890"} {
		_, legacy := proxyEnv([]byte("all_proxy=" + value))
		if !legacy {
			t.Fatalf("legacy proxy missed: %s", value)
		}
	}
}

func TestClaudeScanDoesNotMatchPromptOrReadOtherEnvironments(t *testing.T) {
	root := t.TempDir()
	fixture := func(pid, comm, args, env string) {
		base := filepath.Join(root, pid)
		if err := os.Mkdir(base, 0700); err != nil {
			t.Fatal(err)
		}
		for file, value := range map[string]string{"comm": comm, "cmdline": args} {
			if err := os.WriteFile(filepath.Join(base, file), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if env != "" {
			if err := os.WriteFile(filepath.Join(base, "environ"), []byte(env), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	fixture("12", "claude\n", "/usr/bin/claude\x00", "HTTPS_PROXY=http://127.0.0.1:7890\x00ANTHROPIC_API_KEY=secret")
	fixture("13", "node\n", "/usr/bin/node\x00/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js\x00", "http_proxy=http://localhost:7890")
	fixture("14", "bash\n", "bash\x00-c\x00claude\x00", "HTTP_PROXY=http://unrelated:7890")
	fixture("15", "node\n", "node\x00app.js\x00claude\x00", "HTTP_PROXY=http://unrelated:7890")
	fixture("16", "claude\n", "claude\x00", "")
	processes, unreadable := scanClaude(root)
	if len(processes) != 2 || unreadable != 1 {
		t.Fatalf("unexpected scan: %+v unreadable=%d", processes, unreadable)
	}
	for _, p := range processes {
		if !p.Legacy || strings.Contains(strings.Join(p.Vars, " "), "secret") {
			t.Fatalf("unsafe result: %+v", p)
		}
	}
}

func TestLegacyProxyCoreConfiguration(t *testing.T) {
	if _, err := legacyConfig("", "secret"); err == nil {
		t.Fatal("missing interface accepted")
	}
	if _, err := legacyConfig("zt-test", ""); err == nil {
		t.Fatal("missing API secret accepted")
	}
	b, err := legacyConfig("zt-test", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c["bind-address"] != "127.0.0.1" || c["allow-lan"] != false || c["mixed-port"] != float64(7890) {
		t.Fatal("proxy exposed outside loopback")
	}
	if c["tun"].(map[string]any)["enable"] != false {
		t.Fatal("compatibility proxy must not create another TUN")
	}
	proxy := c["proxies"].([]any)[0].(map[string]any)
	if proxy["interface-name"] != "zt-test" || proxy["type"] != "direct" {
		t.Fatal("outbound not bound to exit interface")
	}
	dns := c["dns"].(map[string]any)
	if dns["listen"] != "" {
		t.Fatal("compatibility proxy must not expose a DNS listener")
	}
	for _, field := range []string{"default-nameserver", "nameserver"} {
		resolvers, ok := dns[field].([]any)
		if !ok || len(resolvers) != 2 {
			t.Fatalf("unexpected DNS upstreams for %s: %v", field, dns[field])
		}
		for _, ns := range resolvers {
			if ns != "https://1.1.1.1/dns-query#出口" && ns != "https://8.8.8.8/dns-query#出口" {
				t.Fatalf("unencrypted or unbound DNS upstream in %s: %v", field, ns)
			}
		}
	}

	// Run the exact bundled mihomo parser without listeners or network traffic.
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("bundled core parser validation uses linux amd64")
	}
	f, err := os.Open("../../installer/redist/meshcore-linux/mihomo-linux-amd64-compatible-v1.19.32.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	dir := t.TempDir()
	exe := filepath.Join(dir, "xtmesh-core")
	out, err := os.OpenFile(exe, os.O_CREATE|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, z)
	out.Close()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config.json")
	if err := os.WriteFile(config, b, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-t", "-d", dir, "-f", config)
	result, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bundled core rejected config: %v\n%s", err, result)
	}
}
