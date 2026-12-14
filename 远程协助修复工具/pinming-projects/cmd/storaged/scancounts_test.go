package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestScanCountsFollowPublishedVersions(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	const id = "图纸共享"
	path := scanDetailsPath(root, id)
	check := func(active string, complete bool, synced, unsynced, checking int64) {
		t.Helper()
		counts, err := scanSyncCounts(ctx, root, id, active)
		if err != nil || counts.Note == "" || counts.Complete != complete ||
			counts.Synced != synced || counts.Unsynced != unsynced || counts.Checking != checking {
			t.Fatalf("%s: %+v, err %v", active, counts, err)
		}
		for status, want := range map[string]int64{"synced": synced, "unsynced": unsynced, "checking": checking} {
			got := readScanPage(t, root, id, active, status, "", "", 100)
			if int64(len(got.Rows)) != want {
				t.Fatalf("totals disagree with %s list: %d versus %+v", status, want, got)
			}
		}
	}
	check("", false, 0, 0, 0)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read created the detail index", err)
	}
	files := []scanCloudFile{{Path: "目录", Dir: true}, {Path: "目录/合同", FileID: 3}, {Path: "修改"}, {Path: "新增"}}
	if !observeScanDetails(ctx, root, id, "old", true, false, files) {
		t.Fatal("initial observation failed")
	}
	check("old", true, 1, 2, 0)
	stageScanDetails(ctx, root, id, "new")
	check("old", true, 1, 2, 0)
	check("new", true, 3, 0, 0)
	check("", true, 0, 3, 0)
	check("unrelated", false, 0, 0, 3)
	// Running totals and the list must still refer to the last committed
	// inventory even while its replacement is writing the same database.
	err := replaceScanDetails(ctx, path, scanDetailVersion{}, func(visit func(scanCloudFile) error) error {
		if err := visit(scanCloudFile{Path: "未完成"}); err != nil {
			return err
		}
		check("new", true, 3, 0, 0)
		return errors.New("scan interrupted")
	})
	if err == nil {
		t.Fatal("incomplete inventory committed")
	}
	check("new", true, 3, 0, 0)
	if !observeScanDetails(ctx, root, id, "new", true, false, files[:1]) {
		t.Fatal("empty inventory failed")
	}
	check("new", true, 0, 0, 0) // A known empty share is different from a missing inventory.
	if err := forgetScanDetails(ctx, root, id); err != nil {
		t.Fatal(err)
	}
	check("new", false, 0, 0, 0)
}

func TestScanCountsLargeReleasedIndex(t *testing.T) {
	if testing.Short() {
		t.Skip("large detail index")
	}
	// Exactly the published CS1.0.58 schema. Count without a rebuild, a
	// directory walk, or one returned result row per file.
	ctx := context.Background()
	root := t.TempDir()
	const id = "正在交付的中文资料"
	db, err := openScanDetailsWriter(scanDetailsPath(root, id))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, scanDetailsSchema+`
INSERT INTO scan_view VALUES(1,'prior',1,'next','2026-01-01T00:00:00Z');
WITH RECURSIVE files(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM files WHERE i<210503)
INSERT INTO scan_files SELECT printf('原稿/%06d.pdf',i),10,(i<=210500) FROM files;`)
	if err != nil {
		t.Fatal(err)
	}
	var a, b, c int
	var plan string
	if err := db.QueryRowContext(ctx, "EXPLAIN QUERY PLAN SELECT COUNT(*) FROM scan_files WHERE matched=0").Scan(&a, &b, &c, &plan); err != nil || !strings.Contains(plan, "COVERING INDEX scan_files_matched") {
		t.Fatalf("unmatched count did not use the existing covering index: %s %v", plan, err)
	}
	start := time.Now()
	counts, err := scanSyncCounts(ctx, root, id, "prior")
	if err != nil || !counts.Complete || counts.Synced != 210500 || counts.Unsynced != 3 || counts.Checking != 0 {
		t.Fatal(counts, err)
	}
	t.Logf("210503 scan records: %v, %d waiting", time.Since(start), counts.Unsynced)
}
