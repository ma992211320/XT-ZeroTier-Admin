package main

import (
	"log"
	"time"

	"pinming-projects/internal/store"
)

const (
	scanCheckMin   = 5 * time.Minute
	scanCheckMax   = 30 * time.Minute
	scanMaxWatches = 64
)

type scanCloudWorker struct {
	shares    map[string]*scanSchedule
	watches   int
	published string // snapshot validated or committed by the single worker this pass
}

// Only full, successfully completed passes create a checkpoint. No file names or file lists are needed here.
type scanCheckpoint struct {
	Snapshot  string
	Completed time.Time
	Elapsed   time.Duration
	Progress  ScanCloudProgress
}

func (c scanCheckpoint) readyFor(snapshot string) bool {
	return snapshot != "" && c.Snapshot == snapshot && c.Progress.State == "ready" && c.Progress.Snapshot == snapshot
}

type scanChangeWatch interface {
	changed() (bool, error)
	close()
}

type scanSchedule struct {
	detailsChecked string // active snapshot already checked for a legacy detail manifest this service session
	check          scanCheckpoint
	recheckBy      time.Time
	retryAt        time.Time
	failures       int
	failedSnapshot string
	dirty          bool
	watch          scanChangeWatch
	nextWatch      time.Time
	restoreReady   bool
}

func loadScanSchedule(root, id string, now time.Time) *scanSchedule {
	s := &scanSchedule{}
	var c scanCheckpoint
	if readScanJSON(scanCloudFilePath(root, id, "schedule"), &c) != nil ||
		!c.readyFor(c.Snapshot) || c.Completed.IsZero() || c.Completed.After(now) ||
		c.Elapsed < 0 || now.Sub(c.Completed) >= scanCheckMax {
		return s
	}
	// A stopped service might have missed filesystem events. Also never restore a pass interrupted mid-scan.
	var p ScanCloudProgress
	if readScanJSON(scanCloudFilePath(root, id, "status"), &p) == nil && p.State == "ready" && p.Snapshot == c.Snapshot && p.Updated.Equal(c.Progress.Updated) {
		s.check = c
		s.recheckBy = now.Add(scanCheckMin)
	}
	return s
}

func (s *scanSchedule) due(active string, now time.Time) bool {
	if s.failures > 0 {
		return active != s.failedSnapshot || !now.Before(s.retryAt)
	}
	if active == "" || active != s.check.Snapshot || s.check.Completed.IsZero() || s.check.Completed.After(now) {
		return true
	}
	// A slow full traversal needs idle time. Coalesced filesystem events can bring a check forward.
	d := min(s.check.Elapsed, scanCheckMax)
	interval := min(scanCheckMax, max(scanCheckMin, 4*d))
	if s.dirty {
		interval = min(scanCheckMin, max(time.Minute, d))
	} else if s.watch != nil {
		interval = scanCheckMax
	}
	return !now.Before(s.check.Completed.Add(interval)) || (!s.recheckBy.IsZero() && !now.Before(s.recheckBy))
}

func (s *scanSchedule) recordFailure(active string, now time.Time) {
	if s.failedSnapshot != active {
		s.failures = 0
	}
	s.failedSnapshot = active
	s.failures = min(s.failures+1, 6)
	s.retryAt = now.Add(min(time.Minute<<(s.failures-1), scanCheckMax))
}

func (s *scanSchedule) recordSuccess(root, id, snapshot string, start, end time.Time) {
	c := scanCheckpoint{Snapshot: snapshot, Completed: end, Elapsed: end.Sub(start)}
	// Persist a compact checkpoint only when the local completion report belongs to this exact website generation.
	if readScanJSON(scanCloudFilePath(root, id, "status"), &c.Progress) != nil || !c.readyFor(snapshot) {
		s.recordFailure(snapshot, end)
		return
	}
	s.failures = 0
	s.recheckBy = time.Time{}
	s.restoreReady = false
	s.check = c
	if err := writeScanJSON(scanCloudFilePath(root, id, "schedule"), s.check); err != nil {
		log.Printf("无法保存扫描共享检查时间（%s）：%v", id, err)
	}
}

func (w *scanCloudWorker) reconcile(ids []string) {
	if w.shares == nil {
		w.shares = make(map[string]*scanSchedule)
	}
	for id, s := range w.shares {
		if !containsStr(ids, id) {
			w.closeWatch(s)
			delete(w.shares, id)
		}
	}
}

func (w *scanCloudWorker) closeWatch(s *scanSchedule) {
	if s.watch != nil {
		s.watch.close()
		s.watch = nil
		w.watches--
	}
}

func (w *scanCloudWorker) closeWatches() {
	for _, s := range w.shares {
		w.closeWatch(s)
	}
}

func (w *scanCloudWorker) controlUnavailable() {
	w.closeWatches()
	now := time.Now()
	for _, s := range w.shares {
		s.restoreReady = true
		if s.recheckBy.IsZero() {
			s.recheckBy = now.Add(scanCheckMin)
		}
	}
}

func (w *scanCloudWorker) pollWatch(st *store.Store, id string, s *scanSchedule, now time.Time) {
	if s.watch != nil {
		changed, err := s.watch.changed()
		s.dirty = s.dirty || changed || err != nil
		if err != nil {
			w.closeWatch(s)
			s.nextWatch = now.Add(scanCheckMin)
		}
		return
	}
	if w.watches >= scanMaxWatches || now.Before(s.nextWatch) {
		return
	}
	s.nextWatch = now.Add(scanCheckMax)
	root, _, err := st.ResolveScan(id, "")
	if err != nil {
		return
	}
	if s.watch = openScanChangeWatch(root); s.watch != nil {
		w.watches++
		s.nextWatch = time.Time{}
	}
}
