package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogRefreshRetainsUnavailableScanSnapshot(t *testing.T) {
	s := newTestStore(t)
	base := t.TempDir()
	root := filepath.Join(base, "root")
	if err := os.MkdirAll(filepath.Join(root, "已有资料"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateScanShare("备份共享", root); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	if err := os.Rename(root, filepath.Join(base, "unavailable")); err != nil {
		t.Fatal(err)
	}
	s.RequestCatalogRefresh()
	s.SyncCatalog()
	_, hits, err := s.QueryCatalog(t.Context(), &Device{Admin: true}, "已有资料")
	if err != nil || len(hits) != 1 {
		t.Fatalf("temporary disk outage replaced the usable snapshot: %+v, %v", hits, err)
	}
}

func TestCatalogRefreshRejectsScanOlderThanMutations(t *testing.T) {
	s := newTestStore(t)
	sh, root := mustScanShare(t, s, "会变化的共享")
	s.SyncCatalog()
	_, _, before := s.catalogSnapshot()
	s.catalog.mu.Lock()
	generation := s.catalog.scanGenerations[sh.ID]
	s.catalog.mu.Unlock()
	work := catalogRefreshWork{scanGenerations: map[string]uint64{sh.ID: generation}}
	stale := []scannedCatalog{{
		source: catalogScan{ShareID: sh.ID, ShareName: sh.Name, Root: root},
		items:  before[sh.ID],
	}}
	assertMissing := func(query string) {
		t.Helper()
		_, hits, err := s.QueryCatalog(t.Context(), &Device{Admin: true}, query)
		if err != nil || len(hits) != 0 {
			t.Fatalf("stale scan restored %q: %+v, %v", query, hits, err)
		}
	}

	if err := s.RemoveScan(EncodeScanID(sh.ID, "扫描文件/合同.pdf")); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	s.publishCatalogRefresh(work, nil, stale)
	assertMissing("合同.pdf")

	nextRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(nextRoot, "新资料.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RebindScanShare(sh.ID, nextRoot); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	s.publishCatalogRefresh(work, nil, stale)
	assertMissing("已有.txt")
	_, _, after := s.catalogSnapshot()
	if !hasCatalogName(after[sh.ID], "新资料.txt") {
		t.Fatalf("rebinding discarded newer scan: %+v", after[sh.ID])
	}

	if err := s.DeleteShare(sh.ID); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	s.publishCatalogRefresh(work, nil, stale)
	assertMissing("已有.txt")
	assertMissing("新资料.txt")
}

func TestCatalogRefreshCoalescesQueuedAndActiveRequests(t *testing.T) {
	// Take work explicitly to hold it active without relying on disk timing.
	s := &Store{catCtx: t.Context(), catalog: catalogState{refreshWake: make(chan struct{}, 1)}}
	s.RequestCatalogRefresh()
	s.RequestCatalogRefresh()
	work, ok := s.takeCatalogRefresh()
	if !ok || !work.full || !s.CatalogRefreshing() {
		t.Fatal("no pending full refresh")
	}
	s.RequestCatalogRefresh()
	s.RequestCatalogRefresh()
	if s.catalog.fullPending {
		t.Fatal("requests during a full refresh queued another one")
	}
	s.catalog.fullRunning = false
	if _, ok := s.takeCatalogRefresh(); ok || s.CatalogRefreshing() {
		t.Fatal("full refresh did not become idle")
	}
}
