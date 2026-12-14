package meshtraffic

import (
	"fmt"
	"testing"
	"time"
)

func sampleConnection(id, path string, up, down int64) Connection {
	return Connection{ID: id, Start: "2026-11-12T00:00:00Z", Upload: up, Download: down,
		Metadata: Metadata{ProcessPath: path, Host: "downloads.example.test", DestinationIP: "203.0.113.10", DestinationPort: "443", Network: "tcp"},
		Chains:   []string{"出口"}}
}

func TestSampledProgramTotalsRetainFinishedConnectionsAndCalculateRates(t *testing.T) {
	var tracker Tracker
	now := time.Now()
	first := sampleConnection("one", `C:\Browser\chrome.exe`, 100, 1000)
	view := tracker.Update("core/1", "XT", Snapshot{UploadTotal: 100, DownloadTotal: 1000, Connections: []Connection{first}}, now)
	if len(view.Programs) != 1 || view.Download != 1000 || view.Down != 0 || view.Programs[0].Name != "chrome.exe" {
		t.Fatal(view)
	}
	first.Upload, first.Download = 200, 5000
	second := sampleConnection("two", `c:\browser\CHROME.EXE`, 50, 300)
	view = tracker.Update("core/1", "XT", Snapshot{UploadTotal: 250, DownloadTotal: 5300, Connections: []Connection{first, second}}, now.Add(2*time.Second))
	if len(view.Programs) != 1 || view.Download != 5300 || view.Up != 50 || view.Down != 2000 || view.Active != 2 {
		t.Fatal(view)
	}
	view = tracker.Update("core/1", "XT", Snapshot{UploadTotal: 250, DownloadTotal: 5300}, now.Add(3*time.Second))
	if view.Active != 0 || view.Down != 0 || view.Download != 5300 || len(view.Programs[0].Connections) != 2 || view.Programs[0].Connections[0].Active {
		t.Fatal("closed traffic was discarded or still shown as downloading", view)
	}
	view = tracker.Update("core/1", "XT", Snapshot{UploadTotal: 250, DownloadTotal: 5300}, now.Add(20*time.Minute))
	if view.Download != 5300 || view.Upload != 250 || view.Programs[0].ConnectionCount != 2 || len(view.Programs[0].Connections) != 0 || len(tracker.records) != 0 {
		t.Fatal("archiving lost program totals", view)
	}
}

func TestProcessAttributionCanImproveWithoutDoubleCounting(t *testing.T) {
	var tracker Tracker
	now := time.Now()
	connection := sampleConnection("one", "", 1, 100)
	tracker.Update("xt/1", "XT", Snapshot{DownloadTotal: 100, Connections: []Connection{connection, connection}}, now)
	connection.Metadata.ProcessPath = `C:\Tools\download.exe`
	connection.Download = 200
	view := tracker.Update("xt/1", "XT", Snapshot{DownloadTotal: 200, Connections: []Connection{connection}}, now.Add(time.Second))
	if view.Download != 200 || len(view.Programs) != 1 || view.Programs[0].Name != "download.exe" || view.Down != 100 {
		t.Fatal(view)
	}
	// A counter reset for an individual flow retains its previously recorded
	// bytes. A full core restart below starts a new recording period instead.
	connection.Download = 5
	view = tracker.Update("xt/1", "XT", Snapshot{DownloadTotal: 205, Connections: []Connection{connection}}, now.Add(2*time.Second))
	if view.Download != 205 || view.Down != 0 {
		t.Fatal(view)
	}
	view = tracker.Update("xt/2", "XT", Snapshot{DownloadTotal: 5, Connections: []Connection{connection}}, now.Add(3*time.Second))
	if view.Download != 5 || view.Programs[0].ConnectionCount != 1 || view.StartedAt != now.Add(3*time.Second).Format(time.RFC3339) {
		t.Fatal("a new core inherited the old recording", view)
	}
	connection.Download = 1
	view = tracker.Update("xt/2", "XT", Snapshot{DownloadTotal: 1, Connections: []Connection{connection}}, now.Add(4*time.Second))
	if view.Download != 1 {
		t.Fatal("counter rollback did not reset the core recording", view)
	}
}

func TestHistoryIsBoundedWithoutLosingRecordedBytes(t *testing.T) {
	var tracker Tracker
	now := time.Now()
	connections := make([]Connection, maxRecords+200)
	for i := range connections {
		connections[i] = sampleConnection(fmt.Sprint(i), `C:\Tools\download.exe`, 1, 10)
	}
	tracker.Update("core/1", "XT", Snapshot{UploadTotal: int64(len(connections)), DownloadTotal: int64(len(connections) * 10), Connections: connections}, now)
	view := tracker.Update("core/1", "XT", Snapshot{UploadTotal: int64(len(connections)), DownloadTotal: int64(len(connections) * 10)}, now.Add(time.Second))
	if len(tracker.records) > maxRecords || view.Download != int64(len(connections)*10) || view.Programs[0].ConnectionCount != len(connections) || len(view.Programs[0].Connections) != maxTargets {
		t.Fatal("bounded history lost counters or exceeded the target limit", view.Download, len(tracker.records))
	}
}
