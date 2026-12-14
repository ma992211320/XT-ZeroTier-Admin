package store

import (
	"maps"
	"time"
)

const catalogRefreshInterval = 30 * time.Minute

// RequestCatalogRefresh schedules one background refresh of the search index.
// An active or already queued full refresh satisfies subsequent requests.
func (s *Store) RequestCatalogRefresh() {
	s.scheduleCatalogRefresh(false)
}

// CatalogRefreshing reports whether a background refresh is queued or running.
func (s *Store) CatalogRefreshing() bool {
	if s == nil || s.catCtx == nil || s.catCtx.Err() != nil {
		return false
	}
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	return s.catalog.refreshIdle != nil
}

func (s *Store) scheduleCatalogRefresh(mutation bool) {
	if s == nil || s.catCtx == nil || s.catCtx.Err() != nil {
		return
	}
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	if mutation {
		// A restore performed during a previous disk walk needs another pass.
		s.catalog.regularGeneration++
	} else if s.catalog.fullRunning || s.catalog.fullPending {
		return
	}
	s.catalog.fullPending = true
	s.catalog.wakeRefreshLocked()
}

func (s *Store) scheduleScanRefresh(id string, discard, refresh bool) {
	if s == nil || s.catCtx == nil || s.catCtx.Err() != nil {
		return
	}
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	s.catalog.scanGenerations[id]++
	if discard {
		if _, exists := s.catalog.scanItems[id]; exists {
			delete(s.catalog.scanItems, id)
			s.catalog.rev++
		}
	}
	if refresh {
		s.catalog.scanPending[id] = struct{}{}
		s.catalog.wakeRefreshLocked()
	} else {
		delete(s.catalog.scanPending, id)
	}
}

func (c *catalogState) wakeRefreshLocked() {
	if c.refreshIdle == nil {
		c.refreshIdle = make(chan struct{})
	}
	select {
	case c.refreshWake <- struct{}{}:
	default:
	}
}

func (s *Store) catalogRefreshTicker(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.catCtx.Done():
			return
		case <-ticker.C:
			s.RequestCatalogRefresh()
		}
	}
}

func (s *Store) catalogRefreshLoop() {
	for {
		select {
		case <-s.catCtx.Done():
			return
		case <-s.catalog.refreshWake:
		}
		for s.catCtx.Err() == nil {
			work, ok := s.takeCatalogRefresh()
			if !ok {
				break
			}
			s.runCatalogRefresh(work)
		}
	}
}

type catalogRefreshWork struct {
	full              bool
	regularGeneration uint64
	scanGenerations   map[string]uint64
	scans             map[string]struct{}
}

func (s *Store) takeCatalogRefresh() (catalogRefreshWork, bool) {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	if !s.catalog.fullPending && len(s.catalog.scanPending) == 0 {
		if s.catalog.refreshIdle != nil {
			close(s.catalog.refreshIdle)
			s.catalog.refreshIdle = nil
		}
		return catalogRefreshWork{}, false
	}
	work := catalogRefreshWork{
		full:              s.catalog.fullPending,
		regularGeneration: s.catalog.regularGeneration,
		scanGenerations:   maps.Clone(s.catalog.scanGenerations),
		scans:             s.catalog.scanPending,
	}
	s.catalog.fullPending = false
	s.catalog.fullRunning = work.full
	s.catalog.scanPending = make(map[string]struct{})
	return work, true
}

type scannedCatalog struct {
	source catalogScan
	items  []CatalogItem
}

func (s *Store) runCatalogRefresh(work catalogRefreshWork) {
	var regular []CatalogItem
	if work.full {
		for _, project := range s.snapshotProjects("") {
			if s.catCtx.Err() != nil {
				break
			}
			regular = append(regular, s.walkProject(project)...)
		}
		if s.catCtx.Err() == nil {
			regular = append(regular, s.walkAllDrives()...)
		}
	}

	var scans []scannedCatalog
	for _, scan := range s.snapshotScans("") {
		if s.catCtx.Err() != nil {
			break
		}
		if _, pending := work.scans[scan.ShareID]; !work.full && !pending {
			continue
		}
		items, err := collectScanCatalog(s.catCtx, scan)
		if err == nil {
			scans = append(scans, scannedCatalog{source: scan, items: items})
		}
	}
	s.publishCatalogRefresh(work, regular, scans)
}

func (s *Store) publishCatalogRefresh(work catalogRefreshWork, regular []CatalogItem, scans []scannedCatalog) {
	// Bindings and index mutations must still match the snapshots captured
	// before doing disk work. Move/rebind/delete paths take these locks in the
	// same order.
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	s.catalog.fullRunning = false
	if s.catCtx.Err() != nil {
		return
	}
	changed := false
	if work.full && s.catalog.regularGeneration == work.regularGeneration {
		s.catalog.items = regular
		changed = true
	}
	for _, scan := range scans {
		source := scan.source
		current, err := s.shareByIDLocked(source.ShareID)
		if err != nil || !current.IsScan() || current.ExternalPath != source.Root || current.Name != source.ShareName ||
			s.catalog.scanGenerations[source.ShareID] != work.scanGenerations[source.ShareID] {
			continue
		}
		s.catalog.scanItems[source.ShareID] = scan.items
		changed = true
	}
	if changed {
		s.catalog.rev++
	}
}
