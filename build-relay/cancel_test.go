package main

import (
	"context"
	"runtime"
	"testing"
)

func TestOperatorCancellationRetainsReturnedLog(t *testing.T) {
	_, admin, agent := testBroker(t)
	job := enqueue(t, admin, "success", runtime.GOARCH)
	if _, err := agent.Connection.request(context.Background(), "POST", "/v1/jobs/"+job.ID+"/cancel", nil, nil); err == nil {
		t.Fatal("worker was allowed to cancel a job")
	}
	a := claimTest(t, agent, []string{"success"}, runtime.GOARCH)
	if a == nil {
		t.Fatal("job was not assigned")
	}
	r, err := admin.request(context.Background(), "POST", "/v1/jobs/"+job.ID+"/cancel", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if _, err := shortRequest(agent.Connection, "POST", "/v1/jobs/"+job.ID+"/heartbeat", nil, map[string]string{"X-Lease": a.Lease}); err == nil {
		t.Fatal("cancelled worker still received a valid heartbeat")
	}
	if err := buildJob(agent, *a); err != nil {
		t.Fatal(err)
	}
	completed, err := getJob(admin, job.ID)
	if err != nil || completed.Status != "failed" || completed.Error != cancelledError || completed.ResultSHA256 == "" {
		t.Fatalf("cancellation or returned diagnostics lost: %+v %v", completed, err)
	}
	if err := fetchResult(admin, completed, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	queued := enqueue(t, admin, "success", runtime.GOARCH)
	r, err = admin.request(context.Background(), "POST", "/v1/jobs/"+queued.ID+"/cancel", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if claimTest(t, agent, []string{"success"}, runtime.GOARCH) != nil {
		t.Fatal("cancelled queued job was assigned")
	}
}
