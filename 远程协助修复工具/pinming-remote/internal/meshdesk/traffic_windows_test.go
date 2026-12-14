package meshdesk

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pinming-remote/internal/meshtraffic"
)

func TestProgramTrafficAuthenticatesOnlyToOwnedXTListener(t *testing.T) {
	listener, err := net.Listen("tcp4", coreController)
	if err != nil {
		t.Fatal("local traffic fixture cannot bind", err)
	}
	var calls atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/connections" || r.Header.Get("Authorization") != "Bearer fixture-secret" {
			t.Error("unexpected controller request", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"uploadTotal":10,"downloadTotal":100,"connections":[]}`))
	})}
	go server.Serve(listener)
	defer server.Close()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(config, []byte("external-controller: "+coreController+"\nsecret: fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	client, identity, source, err := xtProgramTrafficClient(executable, config)
	if err != nil || source != "XT" || !strings.HasPrefix(identity, "xt/") {
		t.Fatal(identity, source, err)
	}
	defer client.HTTP.CloseIdleConnections()
	snapshot, err := client.Connections(context.Background())
	if err != nil || snapshot.DownloadTotal != 100 || calls.Load() != 1 {
		t.Fatal(snapshot, err, calls.Load())
	}
	if _, _, _, err := xtProgramTrafficClient(filepath.Join(t.TempDir(), "other.exe"), config); err == nil || calls.Load() != 1 {
		t.Fatal("foreign listener received a controller secret", err, calls.Load())
	}
	if err := os.WriteFile(config, []byte("external-controller: 203.0.113.10:19190\nsecret: fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := xtProgramTrafficClient(executable, config); err == nil || calls.Load() != 1 {
		t.Fatal("nonlocal controller was accepted", err, calls.Load())
	}
}

func TestProgramTrafficRequestsFreshBackgroundSnapshot(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	app := &App{}
	if view := app.ProgramTraffic(); view.Available || !strings.Contains(view.Message, "正在读取") {
		t.Fatal("missing data advertised as a current snapshot", view)
	}
	if _, err := os.Stat(trafficRequestPath()); err != nil {
		t.Fatal("opening details did not request a background snapshot", err)
	}
	view := meshtraffic.View{Available: true, Source: "XT", Download: 123, UpdatedAt: time.Now().Format(time.RFC3339)}
	raw, _ := json.Marshal(view)
	if err := os.WriteFile(trafficStatusPath(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if actual := app.ProgramTraffic(); !actual.Available || actual.Download != 123 {
		t.Fatal(actual)
	}
	view.UpdatedAt = time.Now().Add(-10 * time.Second).Format(time.RFC3339)
	raw, _ = json.Marshal(view)
	os.WriteFile(trafficStatusPath(), raw, 0600)
	if actual := app.ProgramTraffic(); actual.Available || actual.Download != 0 {
		t.Fatal("stale data advertised as current traffic", actual)
	}
}
