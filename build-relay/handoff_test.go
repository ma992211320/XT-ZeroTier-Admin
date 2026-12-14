package main

import (
	"bytes"
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

func TestIdleUpgradeHandoffSurvivesRestartAndPreservesWorker(t *testing.T) {
	b, admin, agent := testBroker(t)
	job := enqueue(t, admin, "success", runtime.GOARCH)
	a := claimTest(t, agent, []string{"success"}, runtime.GOARCH)
	if _, err := agent.Connection.request(context.Background(), "POST", "/v1/jobs/"+job.ID+"/handoff", nil, map[string]string{"X-Lease": "wrong", "X-Agent-Version": appVersion}); err == nil {
		t.Fatal("handoff allowed without lease")
	}
	r, err := agent.Connection.request(context.Background(), "POST", "/v1/jobs/"+job.ID+"/handoff", nil, map[string]string{"X-Lease": a.Lease, "X-Agent-Version": appVersion})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if err := buildJob(agent, *a); err != nil {
		t.Fatal(err)
	}
	reloaded, err := newBroker(b.config)
	if err != nil || reloaded.handoffs[agent.ID].Job != job.ID {
		t.Fatal("handoff pause was lost", err)
	}
	next := enqueue(t, admin, "success", runtime.GOARCH)
	if claimTest(t, agent, []string{"success"}, runtime.GOARCH) != nil {
		t.Fatal("old client received another job during replacement")
	}
	body, _ := json.Marshal(map[string]any{"platform": runtime.GOOS, "arch": runtime.GOARCH, "recipes": []string{"success"}, "machine_id": strings.Repeat("a", 64), "agent_version": appVersion})
	r, err = shortRequest(agent.Connection, "POST", "/v1/claim", bytes.NewReader(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var accepted Assignment
	if err := json.NewDecoder(r.Body).Decode(&accepted); err != nil {
		t.Fatal(err)
	}
	if accepted.Job.ID != next.ID {
		t.Fatal("new client did not resume assignments")
	}
}
