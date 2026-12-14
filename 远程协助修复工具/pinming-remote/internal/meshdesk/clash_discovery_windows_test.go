package meshdesk

import (
	"context"
	"fmt"
	winio "github.com/Microsoft/go-winio"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"pinming-remote/internal/meshclash"
	"strings"
	"testing"
	"time"
)

func TestNativeCoreArgsReadOnly(t *testing.T) {
	args, err := nativeProcessArgs(uint32(os.Getpid()))
	if err != nil || len(args) == 0 {
		t.Fatal("native startup arguments unavailable", err)
	}
}
func TestDynamicPipeBelongsToObservedCoreAndAcceptsRequests(t *testing.T) {
	pipe := fmt.Sprintf(`\\.\pipe\verge-mihomo-sidecar-release-xt-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	listener, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"mixed-port":7897,"tun":{"enable":false,"device":"Mihomo"}}`)
	})}
	go server.Serve(listener)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := clashControlClient(meshclash.Endpoint{Pipe: pipe, Secret: "test-only"}, uint32(os.Getpid()))
	defer c.HTTP.CloseIdleConnections()
	if _, err = c.Config(ctx); err != nil {
		t.Fatal("scoped pipe did not work", err)
	}
	wrong := clashControlClient(meshclash.Endpoint{Pipe: pipe, Secret: "test-only"}, uint32(os.Getpid()+1))
	defer wrong.HTTP.CloseIdleConnections()
	if _, err = wrong.Config(ctx); err == nil || !strings.Contains(err.Error(), "不属于") {
		t.Fatal("foreign pipe owner accepted", err)
	}
}
func TestStalePipeFallsBackToOwnedTCPController(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"mixed-port":7897,"tun":{"enable":false,"device":"Mihomo"}}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "portable-clash.yaml")
	raw := fmt.Sprintf("external-controller-pipe: '\\\\.\\pipe\\verge-mihomo-xt-nonexistent-%d'\nexternal-controller: '%s'\nsecret: test-only\n", time.Now().UnixNano(), strings.TrimPrefix(server.URL, "http://"))
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	c, attempts, err := discoverClashDetailed(clashProcess{PID: uint32(os.Getpid()), Path: os.Args[0], Args: []string{os.Args[0], "-f", path}}, meshclash.Journal{})
	if err != nil || c == nil {
		t.Fatalf("TCP fallback failed: %v %+v", err, attempts)
	}
	defer c.client.HTTP.CloseIdleConnections()
	if !strings.HasPrefix(c.client.URL, "http://127.0.0.1:") {
		t.Fatal("not TCP fallback")
	}
	for _, attempt := range attempts {
		if strings.Contains(attempt.Result, "test-only") {
			t.Fatal("secret in discovery diagnostics")
		}
	}
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	var n int
	fmt.Sscan(port, &n)
	ports, e := tcpListeners(uint32(os.Getpid()))
	if e != nil || !ports[n] {
		t.Fatal("TCP listener PID mapping failed", e)
	}
}
func TestPortableConfigAndCommandLinePipeOverride(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	pipe := fmt.Sprintf(`\\.\pipe\verge-mihomo-service-xt-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	listener, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer runtime-only" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"mixed-port":7897,"tun":{"enable":false,"device":"Mihomo"}}`)
	})}
	go server.Serve(listener)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "runtime.yaml")
	os.WriteFile(path, []byte("secret: stale-file-secret\n"), 0600)
	c, attempts, err := discoverClashDetailed(clashProcess{PID: uint32(os.Getpid()), Path: os.Args[0], Args: []string{os.Args[0], "-f", path, "-ext-ctl-pipe", pipe, "-secret=runtime-only"}}, meshclash.Journal{})
	if err != nil || c == nil {
		t.Fatalf("runtime pipe/secret override failed: %v %+v", err, attempts)
	}
	defer c.client.HTTP.CloseIdleConnections()
}

func TestObservedScopedPipeDiscoveredWhenConfigsAreAbsent(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	pipe := fmt.Sprintf(`\\.\pipe\verge-mihomo-sidecar-release-xt-enumeration-%d-%d`, os.Getpid(), time.Now().UnixNano())
	listener, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"mixed-port":7897,"tun":{"enable":false,"device":"Mihomo"}}`)
	})}
	go server.Serve(listener)
	defer server.Close()
	found := false
	for _, name := range clashPipeNames() {
		if strings.EqualFold(name, pipe) {
			found = true
		}
	}
	if !found {
		t.Fatal("scoped pipe was not enumerated")
	}
	c, attempts, err := discoverClashDetailed(clashProcess{PID: uint32(os.Getpid()), Path: os.Args[0], Args: []string{os.Args[0]}}, meshclash.Journal{})
	if err != nil || c == nil {
		t.Fatalf("observed-pipe fallback failed: %v %+v", err, attempts)
	}
	defer c.client.HTTP.CloseIdleConnections()
}
func TestReadOnlyInstalledClashDiscovery(t *testing.T) {
	process := clashRunningProcess()
	if process.PID == 0 {
		t.Skip("worker has no running Clash core; no live application integration tested")
	}
	_, attempts, err := discoverClashDetailed(process, meshclash.Journal{})
	t.Logf("read-only discovery for core PID %d: err=%v, attempts=%+v", process.PID, err, attempts)
	// A disabled/unavailable controller is a supported degraded state, not a
	// license to write adapter settings during the build's read-only validation.
}
