package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pinming-projects/internal/proto"
)

func TestSharedCountsCoverEveryRetainedProject(t *testing.T) {
	root := t.TempDir()
	var projects []proto.Project
	var enabled []string
	for i := 0; i < 18; i++ {
		id := fmt.Sprint(i)
		indexedDetailProject(t, root, id, "资料.txt")
		projects = append(projects, proto.Project{ID: id, ShareID: "sh"})
		enabled = append(enabled, id)
	}
	projects = append(projects, proto.Project{ID: "off", ShareID: "sh"}, proto.Project{ID: "foreign", ShareID: "other"}, proto.Project{ID: "new", ShareID: "sh"})
	enabled = append(enabled, "foreign", "new")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/projects" || r.URL.Query().Get("shareId") != "sh" {
			t.Error(r.URL)
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": projects})
	}))
	defer srv.Close()
	app := NewApp(&Bootstrap{Root: root})
	app.cli.base = srv.URL
	app.detailScopes.remember("project", root, true, enabled, nil)
	counts, err := app.GetSyncDetailCounts("share", "sh")
	if err != nil || counts.Complete || counts.Note == "" || counts.Unsynced != 18 || counts.Synced != 0 || counts.Checking != 0 {
		t.Fatal(counts, err)
	}
	app.detailScopes.remember("project", root, true, enabled[:18], nil)
	counts, err = app.GetSyncDetailCounts("share", "sh")
	if err != nil || !counts.Complete || counts.Unsynced != 18 {
		t.Fatal(counts, err)
	}
	counts, err = app.GetSyncDetailCounts("project", "new")
	if err != nil || counts.Complete || counts.Note == "" {
		t.Fatal(counts, err)
	}
}

func TestScanTransferRemaining(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		phase       string
		total, done int
		age         time.Duration
		want        int
	}{
		{"syncing", 210500, 196665, 0, 13835}, {"syncing", 42, 42, 0, 0}, {"syncing", 15, 20, 0, -1},
		{"scanning", 999, 0, 0, -1}, {"reusing", 240, 2, 0, -1}, {"verifying", 512, 20, 0, 0},
		{"publishing", 512, 512, 0, 0}, {"syncing", 9, 1, 5 * time.Minute, -1}, {"failed", 0, 0, 0, -1},
	} {
		got := scanTransferRemaining(ScanCloudProgress{State: tc.phase, Count: tc.total, Ready: tc.done, Updated: now.Add(-tc.age)}, now)
		if got == nil && tc.want >= 0 || got != nil && *got != tc.want {
			t.Fatalf("%+v, got %v", tc, got)
		}
	}
}

func TestScanCountsBindingReadsProgressSeparately(t *testing.T) {
	root := t.TempDir()
	const share = "扫描共享"
	err := replaceScanDetails(context.Background(), scanDetailsPath(root, share), scanDetailVersion{observed: time.Now().Format(time.RFC3339Nano)}, func(visit func(scanCloudFile) error) error {
		for _, f := range []scanCloudFile{{Path: "目录", Dir: true}, {Path: "目录/甲"}, {Path: "目录/乙"}} {
			if e := visit(f); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := writeScanJSON(scanCloudFilePath(root, share, "status"), ScanCloudProgress{State: "syncing", Count: 3, Ready: 2, Updated: time.Now()}); e != nil {
		t.Fatal(e)
	}
	app := NewApp(&Bootstrap{Root: root})
	app.detailScopes.remember("scan", root, true, []string{share}, nil)
	counts, e := app.GetSyncDetailCounts("scan", share)
	if e != nil || !counts.Complete || counts.Unsynced != 2 || counts.TransferLeft == nil || *counts.TransferLeft != 1 {
		t.Fatalf("%+v %v", counts, e)
	}
}
