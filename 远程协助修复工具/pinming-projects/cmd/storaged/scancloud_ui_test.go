package main

import (
	"os"
	"testing"
	"time"
)

func TestScanCloudProgressUsesPublishedSnapshot(t *testing.T) {
	root := t.TempDir()
	id := "test-share"
	const active = "active-snapshot"
	if err := writeScanJSON(scanCloudFilePath(root, id, "enabled"), true); err != nil {
		t.Fatal(err)
	}
	pending := readScanCloudProgress(root, id, "")
	if pending.State != "pending" || pending.Updated.IsZero() {
		t.Fatalf("missing progress: %+v", pending)
	}
	file := scanCloudFilePath(root, id, "status")
	ready := ScanCloudProgress{State: "ready", Count: 8, Ready: 8, Updated: time.Now()}
	if err := writeScanJSON(file, ready); err != nil {
		t.Fatal(err)
	}
	if actual := readScanCloudProgress(root, id, ""); actual.State != "pending" {
		t.Fatalf("accepted obsolete local ready: %+v", actual)
	}
	if actual := readScanCloudProgress(root, id, active); actual.State != "pending" {
		t.Fatalf("accepted an older release's ready status without a snapshot: %+v", actual)
	}
	ready.Snapshot = "superseded"
	if err := writeScanJSON(file, ready); err != nil {
		t.Fatal(err)
	}
	if actual := readScanCloudProgress(root, id, active); actual.State != "pending" {
		t.Fatalf("accepted ready for a different published version: %+v", actual)
	}
	ready.Snapshot = active
	if err := writeScanJSON(file, ready); err != nil {
		t.Fatal(err)
	}
	if actual := readScanCloudProgress(root, id, active); actual.State != "ready" || actual.Count != 8 {
		t.Fatalf("lost published progress: %+v", actual)
	}
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if actual := readScanCloudProgress(root, id, active); actual.State != "status_unavailable" {
		t.Fatalf("invalid status reported as waiting: %+v", actual)
	}
}
