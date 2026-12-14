package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func poolClaim(t *testing.T, c Connection, machine string, environments []string) *Assignment {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"platform": runtime.GOOS, "arch": runtime.GOARCH, "recipes": []string{"success"}, "machine_id": machine, "environments": environments})
	r, err := shortRequest(c, "POST", "/v1/claim", bytes.NewReader(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode == 204 {
		return nil
	}
	var a Assignment
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		t.Fatal(err)
	}
	return &a
}

func TestPoolUsesIdleCompatiblePhysicalMachine(t *testing.T) {
	b, admin, agent := testBroker(t)
	first := enqueue(t, admin, "success", runtime.GOARCH)
	second := enqueue(t, admin, "success", runtime.GOARCH)
	b.mu.Lock()
	r := b.jobs[first.ID]
	r.Job.Environment = "native"
	b.commit(r)
	b.mu.Unlock()
	a := poolClaim(t, agent.Connection, strings.Repeat("a", 64), nil)
	if a == nil || a.Job.ID != second.ID {
		t.Fatal("worker without native environment received native job")
	}
	other := Connection{Server: admin.Server, Token: b.config.Workers[1].Token}
	if poolClaim(t, other, strings.Repeat("a", 64), []string{"native"}) != nil {
		t.Fatal("same physical computer ran twice")
	}
	a = poolClaim(t, other, strings.Repeat("b", 64), []string{"native"})
	if a == nil || a.Job.ID != first.ID {
		t.Fatal("idle second computer did not receive queued native job")
	}
	if _, err := admin.request(context.Background(), "POST", "/v1/jobs/"+second.ID+"/cancel", nil, nil); err != nil {
		t.Fatal(err)
	}
	enqueue(t, admin, "success", runtime.GOARCH)
	if poolClaim(t, agent.Connection, strings.Repeat("a", 64), nil) != nil {
		t.Fatal("cancelled process may still be stopping")
	}
}

func nameBuild(t *testing.T, b *broker, job Job) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.jobs[job.ID]
	r.Job.Project = "box"
	r.Job.Version = "1.0.0"
	if err := b.commit(r); err != nil {
		t.Fatal(err)
	}
}
func acceptTest(t *testing.T, admin Connection, job Job) {
	t.Helper()
	r, err := admin.request(context.Background(), "POST", "/v1/jobs/"+job.ID+"/accept", nil, map[string]string{"X-Result-SHA256": job.ResultSHA256})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
}
func TestAcceptanceCleanupKeepsCachesLatestAndSourceDependencies(t *testing.T) {
	b, admin, agent := testBroker(t)
	cache := filepath.Join(agent.Work, "shared-cache")
	os.Mkdir(cache, 0700)
	os.WriteFile(filepath.Join(cache, "compiler"), []byte("keep"), 0600)
	old := enqueue(t, admin, "success", runtime.GOARCH)
	nameBuild(t, b, old)
	a := claimTest(t, agent, []string{"success"}, runtime.GOARCH)
	if err := buildJob(agent, *a); err != nil {
		t.Fatal(err)
	}
	old, _ = getJob(admin, old.ID)
	acceptTest(t, admin, old)
	time.Sleep(time.Millisecond)
	latest := enqueue(t, admin, "success", runtime.GOARCH)
	nameBuild(t, b, latest)
	a = claimTest(t, agent, []string{"success"}, runtime.GOARCH)
	if err := buildJob(agent, *a); err != nil {
		t.Fatal(err)
	}
	latest, _ = getJob(admin, latest.ID)
	if _, err := admin.request(context.Background(), "POST", "/v1/jobs/"+latest.ID+"/accept", nil, map[string]string{"X-Result-SHA256": "wrong"}); err == nil {
		t.Fatal("unverified acceptance allowed")
	}
	// A running task depends on the old immutable source: it must not be removed.
	dependent := enqueue(t, admin, "success", runtime.GOARCH)
	b.mu.Lock()
	r := b.jobs[dependent.ID]
	r.Job.SourceJobs = []string{old.ID}
	b.commit(r)
	b.mu.Unlock()
	acceptTest(t, admin, latest)
	if err := cleanupDeliveredBuilds(agent); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(agent.Work, old.ID)); err != nil {
		t.Fatal("referenced source deleted")
	}
	r2, err := admin.request(context.Background(), "POST", "/v1/jobs/"+dependent.ID+"/cancel", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	acceptTest(t, admin, latest)
	if err := cleanupDeliveredBuilds(agent); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(agent.Work, latest.ID), cache} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("latest build or cache deleted", p)
		}
	}
	if _, err := os.Stat(filepath.Join(agent.Work, old.ID)); !os.IsNotExist(err) {
		t.Fatal("old worker build retained")
	}
	old, _ = getJob(admin, old.ID)
	if !old.Pruned || !old.WorkerCleaned {
		t.Fatal("cleanup not recorded", old)
	}
	if _, err := agent.Connection.request(context.Background(), "POST", "/v1/jobs/"+old.ID+"/result", nil, map[string]string{"X-Lease": b.jobs[old.ID].Lease, "X-SHA256": old.ResultSHA256}); err == nil || !strings.Contains(err.Error(), "HTTP 409") {
		t.Fatal("retired build accepted a late upload", err)
	}
	if _, err := os.Stat(filepath.Join(b.config.Data, old.ID, "source.zip")); !os.IsNotExist(err) {
		t.Fatal("old relay source retained")
	}
}
