package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"sync/atomic"

	"errors"
	"pinming-projects/internal/license"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
	"testing"
	"time"
)

func TestScanScheduleCapsIdlePollingAndCoalescesChanges(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct{ elapsed, quiet, changed time.Duration }{
		{time.Second, 5 * time.Minute, time.Minute},
		{3 * time.Minute, 12 * time.Minute, 3 * time.Minute},
		{2 * time.Hour, 30 * time.Minute, 5 * time.Minute},
	} {
		s := scanSchedule{check: scanCheckpoint{Snapshot: "a", Completed: now, Elapsed: tc.elapsed}}
		if s.due("a", now.Add(tc.quiet-time.Nanosecond)) || !s.due("a", now.Add(tc.quiet)) {
			t.Errorf("unexpected idle interval for %s", tc.elapsed)
		}
		s.dirty = true
		if s.due("a", now.Add(tc.changed-time.Nanosecond)) || !s.due("a", now.Add(tc.changed)) {
			t.Errorf("unexpected notification interval for %s", tc.elapsed)
		}
		if !s.due("b", now) || !s.due("", now) {
			t.Fatal("new remote snapshot must be checked immediately")
		}
	}
}

func TestScanScheduleIdleWatchDefersTraversalUntilSafetyCheck(t *testing.T) {
	now := time.Now()
	s := scanSchedule{watch: &fakeScanChangeWatch{}, check: scanCheckpoint{Snapshot: "a", Completed: now, Elapsed: time.Second}}
	if s.due("a", now.Add(30*time.Minute-time.Nanosecond)) || !s.due("a", now.Add(30*time.Minute)) {
		t.Fatal("quiet watched roots should run a full safety check after 30 minutes")
	}
	s.dirty = true
	if !s.due("a", now.Add(time.Minute)) {
		t.Fatal("a notified change should be handled before the safety check")
	}
}

func TestScanScheduleBackoffAppliesWithAndWithoutPublishedVersion(t *testing.T) {
	for _, active := range []string{"", "a"} {
		now := time.Now()
		var s scanSchedule
		for _, wait := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
			s.recordFailure(active, now)
			s.dirty = true
			if s.due(active, now.Add(wait*time.Minute-time.Nanosecond)) || !s.due(active, now.Add(wait*time.Minute)) {
				t.Fatalf("incorrect retry delay %s", wait*time.Minute)
			}
			now = now.Add(wait * time.Minute)
		}
		if !s.due("new", now.Add(-time.Second)) {
			t.Fatal("suppressed a different generation")
		}
		s.recordFailure("new", now)
		if !s.due("new", now.Add(time.Minute)) {
			t.Fatal("retained obsolete failure count")
		}
	}
}

func TestScanScheduleRestoresOnlyCompletedSnapshot(t *testing.T) {
	root := t.TempDir()
	now := time.Now().UTC()
	var s scanSchedule
	status := ScanCloudProgress{State: "ready", Snapshot: "live", Count: 234567, Ready: 234567, Updated: now}
	if err := writeScanJSON(scanCloudFilePath(root, "id", "status"), status); err != nil {
		t.Fatal(err)
	}
	s.recordSuccess(root, "id", "live", now.Add(-time.Hour), now)
	restored := loadScanSchedule(root, "id", now)
	if restored.due("live", now) || !restored.due("other", now) || !restored.due("live", now.Add(5*time.Minute)) {
		t.Fatal("a restart must retain the validated version and soon check for changes missed while offline")
	}
	if restored.check.Progress.Count != status.Count {
		t.Fatal("lost completed progress")
	}
	if early := loadScanSchedule(root, "id", now.Add(-time.Minute)); !early.due("live", now) {
		t.Fatal("restored future checkpoint")
	}
	if stale := loadScanSchedule(root, "id", now.Add(time.Hour)); !stale.due("live", now.Add(time.Hour)) {
		t.Fatal("restored expired checkpoint")
	}
	status.Snapshot = "obsolete"
	if err := writeScanJSON(scanCloudFilePath(root, "id", "status"), status); err != nil {
		t.Fatal(err)
	}
	if old := loadScanSchedule(root, "id", now); !old.due("live", now) {
		t.Fatal("restored wrong generation")
	}
	var mismatched scanSchedule
	mismatched.recordSuccess(root, "id", "live", now, now)
	if mismatched.failures == 0 || mismatched.check.readyFor("live") {
		t.Fatal("accepted completion for another snapshot")
	}
	status.Snapshot = "live"

	status.State = "verifying"
	if err := writeScanJSON(scanCloudFilePath(root, "id", "status"), status); err != nil {
		t.Fatal(err)
	}
	if interrupted := loadScanSchedule(root, "id", now); !interrupted.due("live", now) {
		t.Fatal("unfinished pass was shown as complete")
	}
}

type fakeScanChangeWatch struct{ signalled, closed, broken bool }

func (f *fakeScanChangeWatch) changed() (bool, error) {
	if f.broken {
		return false, errors.New("watch invalidated")
	}
	pending := f.signalled
	f.signalled = false
	return pending, nil
}
func (f *fakeScanChangeWatch) close() { f.closed = true }

func TestScanScheduleWatchReleaseAndRecovery(t *testing.T) {
	now := time.Now()
	f := &fakeScanChangeWatch{signalled: true}
	s := &scanSchedule{watch: f, check: scanCheckpoint{Snapshot: "active", Completed: now, Elapsed: 30 * time.Minute}}
	w := scanCloudWorker{shares: map[string]*scanSchedule{"id": s}, watches: 1}
	w.pollWatch(nil, "id", s, now)
	w.pollWatch(nil, "id", s, now)
	if !s.dirty || f.signalled {
		t.Fatal("coalesced event was lost")
	}
	s.dirty = false
	f.broken = true
	w.pollWatch(nil, "id", s, now)
	if !s.dirty || !f.closed || s.watch != nil || w.watches != 0 {
		t.Fatal("invalid watch did not force a catch-up scan and close its handle")
	}
	f = &fakeScanChangeWatch{}
	s.watch = f
	w.watches++
	s.dirty = false
	w.controlUnavailable()
	if !f.closed || w.watches != 0 || s.check.Snapshot != "active" || s.due("active", now) || !s.restoreReady {
		t.Fatal("transient control error discarded a valid check")
	}
	w.reconcile(nil)
	if len(w.shares) != 0 {
		t.Fatal("revoked share remained scheduled")
	}
	s.watch = &fakeScanChangeWatch{}
	w.shares["id"] = s
	w.watches++
	w.reconcile(nil)
	if s.watch != nil || w.watches != 0 {
		t.Fatal("watch leaked upon removing a live share")
	}
	w.watches = scanMaxWatches
	w.pollWatch(nil, "unwatched", &scanSchedule{}, now)
}

func TestScanScheduleThroughServiceControlRecovery(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	share, err := st.CreateScanShare("test share", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := share.ID
	var active atomic.Value
	active.Store("current")
	var begins atomic.Int32
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path.Base(r.URL.Path) {
		case "retain":
			out := pmcloud.ScanRetainState{Enabled: true, Shares: []string{id}, Active: map[string]string{id: active.Load().(string)}}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": out})
		case "begin":
			begins.Add(1)
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "SCAN_CHANGED"})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer web.Close()
	if err := st.UpdateSettings(func(c *store.Settings) { c.PanelBase = web.URL }); err != nil {
		t.Fatal(err)
	}
	if err := license.Save(st.Root(), &license.File{InstallID: "test", RefreshToken: "test-only", Ticket: license.Ticket{InstallID: "test"}}); err != nil {
		t.Fatal(err)
	}
	if err := writeScanJSON(scanCloudFilePath(st.Root(), id, "enabled"), true); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{st: st}
	defer rt.scanCloud.closeWatches()
	rt.saveScanReady(id, "current", 321)
	var previous scanSchedule
	now := time.Now()
	previous.recordSuccess(st.Root(), id, "current", now.Add(-time.Hour), now)
	run := func() { rt.runScanCloud(context.Background()) }
	run()
	if begins.Load() != 0 {
		t.Fatal("startup needlessly initiated remote snapshot")
	}
	rt.licensePaused.Store(true)
	run()
	rt.licensePaused.Store(false)
	run()
	var p ScanCloudProgress
	if err := readScanJSON(scanCloudFilePath(st.Root(), id, "status"), &p); err != nil || p.State != "ready" || p.Snapshot != "current" || p.Count != 321 || begins.Load() != 0 {
		t.Fatalf("did not restore exact ready state: %v %+v %d", err, p, begins.Load())
	}
	active.Store("replacement")
	run()
	run()
	if begins.Load() != 1 {
		t.Fatalf("server replacement must start one immediate pass; got %d", begins.Load())
	}
	active.Store("another")
	run()
	if begins.Load() != 2 {
		t.Fatalf("backoff masked another server change; got %d", begins.Load())
	}
}
