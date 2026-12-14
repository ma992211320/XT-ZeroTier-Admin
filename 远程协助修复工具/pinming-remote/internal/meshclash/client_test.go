package meshclash

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestControllerLocalOnlyAndSecretNeverInErrors(t *testing.T) {
	for _, raw := range []string{"external-controller: 8.8.8.8:9090\nsecret: top-secret", "external-controller: example.org:9090", "external-controller-pipe: '\\\\remote\\pipe\\verge-mihomo'"} {
		_, err := Parse([]byte(raw))
		if err == nil || strings.Contains(err.Error(), "top-secret") {
			t.Fatal(err)
		}
	}
	e, err := Parse([]byte("external-controller: 0.0.0.0:9097\nsecret: 'hidden'"))
	if err != nil || e.Address != "127.0.0.1:9097" || e.Secret != "hidden" {
		t.Fatal(e, err)
	}
	e, err = Parse([]byte("external-controller-pipe: '\\\\.\\pipe\\verge-mihomo'\nsecret: x"))
	if err != nil || e.Pipe == "" {
		t.Fatal(e, err)
	}
}
func TestControllerPatchChangesOnlyTUNAndVerifies(t *testing.T) {
	enabled := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer hidden" {
			t.Error("missing auth")
		}
		if r.URL.Path != "/configs" {
			t.Error(r.URL.Path)
		}
		if r.Method == "PATCH" {
			raw, _ := io.ReadAll(r.Body)
			if string(raw) != `{"tun":{"enable":false}}` {
				t.Error(string(raw))
			}
			enabled = false
			w.WriteHeader(204)
			return
		}
		if enabled {
			io.WriteString(w, `{"mixed-port":7897,"tun":{"enable":true,"device":"Mihomo"}}`)
		} else {
			io.WriteString(w, `{"mixed-port":7897,"tun":{"enable":false,"device":"Mihomo"}}`)
		}
	}))
	defer server.Close()
	c := Client{HTTP: server.Client(), URL: server.URL, Secret: "hidden"}
	if err := c.SetTUN(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}
func TestHealthNeverFallsBackAndRejectsCONNECTOnly(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" {
			t.Error("not a proxy CONNECT", r.Method)
		}
		w.WriteHeader(502)
	}))
	defer proxy.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(proxy.URL, "http://"))
	n, _ := strconv.Atoi(port)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ProbeTargets(ctx, n, []string{"https://127.0.0.1:9/generate_204"}) {
		t.Fatal("CONNECT failure treated as network health")
	}
	if ProbeTargets(ctx, n, []string{"http://127.0.0.1:9"}) {
		t.Fatal("unencrypted test accepted")
	}
}
func TestFailoverRequiresThreeFailuresAndTwoRecoverySuccesses(t *testing.T) {
	var m Monitor
	for i := 0; i < 2; i++ {
		if got := m.Observe(false, false); got != "clash" {
			t.Fatal(got)
		}
	}
	if got := m.Observe(false, false); got != "xt" {
		t.Fatal(got)
	}
	if got := m.Observe(true, true); got != "xt" {
		t.Fatal("one good retry flapped", got)
	}
	if got := m.Observe(false, true); got != "xt" {
		t.Fatal(got)
	}
	if got := m.Observe(true, true); got != "xt" {
		t.Fatal(got)
	}
	if got := m.Observe(true, true); got != "clash" {
		t.Fatal(got)
	}
}
func TestPersistentTakeoverSurvivesRestartWithoutSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clash-recovery.json")
	j := Journal{Version: 1, ConfigPath: "config.yaml", CorePath: "verge-mihomo.exe", Tun: true, Proxy: ProxyState{Enabled: true, Server: "127.0.0.1:7897"}, Phase: "taking"}
	if err := Save(path, j); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || loaded != j {
		t.Fatal(loaded, err)
	}
	j.Phase = "corrupt"
	Save(path, j)
	if _, err = Load(path); err == nil {
		t.Fatal("bad phase accepted")
	}
}

func TestScopedPipeAndTCPFallbackAreBothRetained(t *testing.T) {
	raw := []byte("external-controller-pipe: '\\\\.\\pipe\\verge-mihomo-sidecar-release-user_123'\nexternal-controller: 127.0.0.1:9097\nsecret: hidden")
	endpoints, err := Endpoints(raw)
	if err != nil || len(endpoints) != 2 || endpoints[0].Pipe == "" || endpoints[1].Address != "127.0.0.1:9097" {
		t.Fatal("scoped pipe hid TCP fallback", len(endpoints), err)
	}
	endpoints, err = Endpoints([]byte("external-controller-pipe: '\\\\remote\\pipe\\verge-mihomo'\nexternal-controller: ':9097'"))
	if err != nil || len(endpoints) != 1 || endpoints[0].Address != "127.0.0.1:9097" {
		t.Fatal(endpoints, err)
	}
	for _, pipe := range []string{`\\remote\pipe\verge-mihomo`, `\\.\pipe\verge-mihomo\other`, `\\.\pipe\verge-mihomo/other`, `\\.\pipe\other-service`} {
		if ValidPipe(pipe) {
			t.Fatal("foreign pipe accepted")
		}
	}
}
func TestStartupControlOverridesSupportSeparateAndEqualsFlags(t *testing.T) {
	o := Startup([]string{"core.exe", "-d", `D:\Portable Clash\data`, "-f=runtime.yaml", "-ext-ctl-pipe", `\\.\pipe\verge-mihomo-user`, "-ext-ctl=127.0.0.1:9098", "--secret=runtime-only"})
	if o.Directory != `D:\Portable Clash\data` || o.File != "runtime.yaml" || !o.HasPipe || !o.HasAddress || !o.HasSecret || o.Secret != "runtime-only" {
		t.Fatal("startup overrides missing")
	}
	control, err := ReadControl([]byte("secret: from-file\n"))
	if err != nil || control.Secret != "from-file" {
		t.Fatal("file secret lost before runtime overrides", err)
	}
}
func TestTUNOnlyControllerIsReadableWithoutProxyPort(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"mixed-port":0,"port":0,"tun":{"enable":true,"device":"Mihomo"}}`)
	}))
	defer s.Close()
	c := Client{HTTP: s.Client(), URL: s.URL}
	cfg, err := c.Config(context.Background())
	if err != nil || cfg.Tun.Enable == nil || !*cfg.Tun.Enable {
		t.Fatal("valid TUN-only controller misreported unavailable", err)
	}
}
