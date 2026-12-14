package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQueryCatalogRanksAndCapsVisibleMatches(t *testing.T) {
	s := newTestStore(t)
	s.SyncCatalog()
	root := CatalogItem{Kind: "project", ShareID: "mine", ProjectID: "project", Name: "Report", IsDir: true, ProjectRoot: true}
	folder := CatalogItem{Kind: "scan", ShareID: "mine", ShareName: "Shared", Name: "Report folder", IsDir: true}
	file := CatalogItem{Kind: "scan", ShareID: "mine", ShareName: "Shared", Name: "Report file"}
	drive := CatalogItem{Kind: "drive", AccountID: 7, Name: "June report"}
	entries := []CatalogItem{
		file, folder, root, drive,
		{Kind: "project", ShareID: "private", Name: "Report", IsDir: true},
		{Kind: "drive", AccountID: 8, Name: "Report", IsDir: true},
	}
	for i := 0; i < 40; i++ {
		entries = append(entries, CatalogItem{Kind: "project", ShareID: "mine", ProjectName: "Report archive", Name: fmt.Sprintf("file-%02d", i)})
	}
	s.catalog.mu.Lock()
	s.catalog.items = entries
	s.catalog.mu.Unlock()

	device := &Device{AccountID: 7, AccountVerifiedUntil: time.Now().Add(time.Hour).Unix(), Perms: map[string]Perm{"mine": {Download: true}}}
	rev, hits, err := s.QueryCatalog(t.Context(), device, "  rePORt ")
	if err != nil || rev <= 0 || len(hits) != catalogQueryLimit {
		t.Fatalf("query: rev=%d hits=%d err=%v", rev, len(hits), err)
	}
	if hits[0] != root || hits[1] != folder || hits[2] != file || hits[3] != drive {
		t.Fatalf("unexpected search order: %+v", hits[:4])
	}
	for _, hit := range hits {
		if hit.ShareID == "private" || hit.AccountID == 8 {
			t.Fatalf("query exposed an unauthorized entry: %+v", hit)
		}
	}
	_, empty, err := s.QueryCatalog(t.Context(), device, " \t ")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty search returned %d items: %v", len(empty), err)
	}
}

func TestQueryCatalogUsesCompletePublishedScanWithoutDiskAccess(t *testing.T) {
	s := newTestStore(t)
	makeScan := func(name string) catalogScan {
		t.Helper()
		root := t.TempDir()
		for _, dir := range []string{"a", filepath.Join("z", "关键词")} {
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		share, err := s.CreateScanShare(name, root)
		if err != nil {
			t.Fatal(err)
		}
		return catalogScan{ShareID: share.ID, ShareName: share.Name, Root: root}
	}
	allowed, denied := makeScan("公开扫描"), makeScan("受限扫描")
	s.SyncCatalog()
	_, _, published := s.catalogSnapshot()
	allowedRows, deniedRows := published[allowed.ShareID], published[denied.ShareID]
	if len(allowedRows) != 3 || len(deniedRows) != 3 {
		t.Fatalf("background worker must collect both complete scan trees: %+v, %+v", allowedRows, deniedRows)
	}
	// Model a long prefix without creating thousands of fixture files.
	prefix := make([]CatalogItem, legacyCatalogScanLimit)
	for i := range prefix {
		prefix[i] = allowedRows[0]
	}
	s.catalog.mu.Lock()
	s.catalog.scanItems[allowed.ShareID] = append(prefix, allowedRows...)
	s.catalog.mu.Unlock()
	if err := os.Remove(filepath.Join(allowed.Root, "z", "关键词")); err != nil {
		t.Fatal(err)
	}

	device := &Device{Perms: map[string]Perm{allowed.ShareID: {Upload: true}}}
	_, legacy := s.CatalogFor(device)
	if len(legacy) != legacyCatalogScanLimit || hasCatalogName(legacy, "关键词") {
		t.Fatalf("legacy catalog changed: %d entries", len(legacy))
	}
	_, hits, err := s.QueryCatalog(t.Context(), device, "关键词")
	if err != nil || len(hits) != 1 || hits[0].ShareID != allowed.ShareID || !hits[0].IsDir ||
		hits[0].Rel != "z" || hits[0].FileID != EncodeScanID(allowed.ShareID, "z/关键词") {
		t.Fatalf("query did not find the published folder beyond the legacy cap: %+v, %v", hits, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, hits, err := s.QueryCatalog(ctx, device, "关键词"); !errors.Is(err, context.Canceled) || len(hits) != 0 {
		t.Fatalf("canceled query returned results: %+v, %v", hits, err)
	}
}
