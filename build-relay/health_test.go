package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHealthPersistenceAndNodeIsolation(t *testing.T) {
	b, admin, agent := testBroker(t)
	report := HealthReport{Platform: runtime.GOOS, Arch: runtime.GOARCH, Hostname: "new-build-host", Status: "ready", Environment: json.RawMessage(`{"status":"verified"}`), Log: "native compiler and installer test passed"}
	body, _ := json.Marshal(report)
	r, err := agent.Connection.request(context.Background(), "POST", "/v1/health", bytes.NewReader(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	r, err = admin.request(context.Background(), "GET", "/v1/workers/test-worker/health", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var received HealthReport
	err = json.NewDecoder(r.Body).Decode(&received)
	r.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if received.Status != "ready" || received.Hostname != report.Hostname || received.Checked.IsZero() {
		t.Fatal("compiler readiness was not recorded")
	}
	other := Connection{Server: admin.Server, Token: b.config.Workers[1].Token}
	if _, err := other.request(context.Background(), "GET", "/v1/workers/test-worker/health", nil, nil); err == nil {
		t.Fatal("worker read another node's health")
	}
	r, err = admin.request(context.Background(), "GET", "/v1/workers", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var workers []WorkerStatus
	err = json.NewDecoder(r.Body).Decode(&workers)
	r.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if workers[0].Health != "ready" || workers[1].Health != "" {
		t.Fatal("health state leaked between nodes")
	}
	reloaded, err := newBroker(b.config)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.health["test-worker"].Status != "ready" {
		t.Fatal("health state did not survive a server restart")
	}
	for _, status := range []string{"checking", "failed"} {
		report.Status = status
		body, _ = json.Marshal(report)
		r, err := agent.Connection.request(context.Background(), "POST", "/v1/health", bytes.NewReader(body), nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}
}
func TestHealthRejectsInvalidReportsAndRetries(t *testing.T) {
	_, _, agent := testBroker(t)
	for _, report := range []HealthReport{
		{Platform: runtime.GOOS, Status: "unknown"},
		{Platform: runtime.GOOS, Status: "ready", Log: strings.Repeat("x", 256<<10+1)},
		{Platform: "wrong-platform", Status: "ready"},
	} {
		body, _ := json.Marshal(report)
		if _, err := agent.Connection.request(context.Background(), "POST", "/v1/health", bytes.NewReader(body), nil); err == nil {
			t.Fatal("invalid health accepted")
		}
	}
	report := HealthReport{Platform: runtime.GOOS, Arch: runtime.GOARCH, Status: "failed", Error: "compiler download failed"}
	if err := saveJSON(filepath.Join(agent.Work, "health-pending.json"), report); err != nil {
		t.Fatal(err)
	}
	correct := agent.Token
	agent.Token = token()
	if err := pendingHealth(agent); err == nil {
		t.Fatal("invalid credential accepted")
	}
	if _, err := os.Stat(filepath.Join(agent.Work, "health-pending.json")); err != nil {
		t.Fatal("undelivered health was discarded")
	}
	agent.Token = correct
	if err := pendingHealth(agent); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(agent.Work, "health-pending.json")); !os.IsNotExist(err) {
		t.Fatal("delivered health not cleared")
	}
}
func TestStartupReportRequiresAnActualVerifiedCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "environment.json")
	for _, status := range []string{"ready", "failed", "verified"} {
		data := append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"status":"`+status+`"}`)...)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := readEnvironmentReport(path)
		if (err == nil) != (status == "verified") {
			t.Fatalf("status=%s err=%v", status, err)
		}
	}
}
func TestToolCacheAuthenticationAndIntegrity(t *testing.T) {
	b, _, agent := testBroker(t)
	dir := t.TempDir()
	name := "go-test.windows-amd64.zip"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("official tool fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	hash, err := fileSHA(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := saveJSON(filepath.Join(dir, "tools.json"), []CachedTool{{File: name, SHA256: hash}}); err != nil {
		t.Fatal(err)
	}
	config := b.config
	config.Tools = dir
	broker, err := newBroker(config)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(broker)
	defer server.Close()
	agent.Server = server.URL
	file := filepath.Join(t.TempDir(), "download.zip")
	if err := download(context.Background(), agent.Connection, "/v1/tools/"+name, file, hash, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Connection.request(context.Background(), "GET", "/v1/tools/tools.json", nil, nil); err == nil {
		t.Fatal("unlisted cache file exposed")
	}
	unauthorized := Connection{Server: server.URL, Token: token()}
	if _, err := unauthorized.request(context.Background(), "GET", "/v1/tools/"+name, nil, nil); err == nil {
		t.Fatal("anonymous tool download accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("changed bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newBroker(config); err == nil {
		t.Fatal("corrupt tool cache accepted")
	}
}
