package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func readScanPage(t *testing.T, root, id, active, filter, search, after string, limit int) SyncDetailPage {
	t.Helper()
	got, err := scanSyncDetails(context.Background(), root, id, active, SyncDetailQuery{Filter: filter, Search: search, After: after, Limit: limit})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestScanDetailsPublicationAndPaging(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "含中文 # 与 %")
	const id = "scan-one"
	files := []scanCloudFile{{Path: "A.pdf", Size: 10, FileID: 1}, {Path: "文档", Dir: true}, {Path: "文档/报价%_表.pdf", Size: 7}, {Path: "文档/说明.pdf", Size: 9}}
	page := readScanPage(t, root, id, "active", "all", "", "", 1)
	if len(page.Rows) != 0 || page.Note == "" {
		t.Fatal(page)
	}
	if _, err := os.Stat(scanDetailsPath(root, id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read created index: %v", err)
	}
	if !observeScanDetails(ctx, root, id, "active", true, false, files) {
		t.Fatal("record observation")
	}
	first := readScanPage(t, root, id, "active", "all", "", "", 2)
	if len(first.Rows) != 2 || first.Next != files[2].Path || first.Rows[0].Status != "synced" || first.Rows[1].Status != "unsynced" {
		t.Fatal(first)
	}
	tail := readScanPage(t, root, id, "active", "all", "", first.Next, 2)
	if len(tail.Rows) != 1 || tail.Rows[0].Path != files[3].Path || tail.Next != "" {
		t.Fatal(tail)
	}
	hit := readScanPage(t, root, id, "active", "unsynced", "%_表.PDF", "", 1)
	if len(hit.Rows) != 1 || hit.Rows[0].Path != files[2].Path || hit.Rows[0].Size != 7 || hit.Next != "" {
		t.Fatal(hit)
	}
	stageScanDetails(ctx, root, id, "staged")
	before := readScanPage(t, root, id, "active", "synced", "", "", 5)
	if len(before.Rows) != 1 {
		t.Fatalf("unpublished shown as synced: %+v", before)
	}
	after := readScanPage(t, root, id, "staged", "synced", "", "", 5)
	if len(after.Rows) != 3 {
		t.Fatalf("confirmed: %+v", after)
	}
	if got := readScanPage(t, root, id, "different", "checking", "", "", 10); len(got.Rows) != 3 {
		t.Fatal(got)
	}
	if got := readScanPage(t, root, id, "", "unsynced", "", "", 10); len(got.Rows) != 3 {
		t.Fatal(got)
	}
	// Rename/delete removed files disappear only when a complete listing replaces the observation.
	err := replaceScanDetails(ctx, scanDetailsPath(root, id), scanDetailVersion{}, func(visit func(scanCloudFile) error) error {
		if err := visit(scanCloudFile{Path: "partial"}); err != nil {
			return err
		}
		return errors.New("disk disconnected")
	})
	if err == nil || len(readScanPage(t, root, id, "staged", "synced", "", "", 5).Rows) != 3 {
		t.Fatal("partial replacement")
	}
}

func TestScanDetailsForgetsDisabledShare(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	files := []scanCloudFile{{Path: "old", Size: 4, FileID: 12}}
	observeScanDetails(ctx, root, "id", "active", true, true, files)
	if err := forgetScanDetails(ctx, root, "id"); err != nil {
		t.Fatal(err)
	}
	if got := readScanPage(t, root, "id", "", "all", "", "", 10); len(got.Rows) != 0 {
		t.Fatal("stale rows after rebinding", got)
	}
}

func TestScanDetailsMigrateOldManifestAndRecover(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	for _, kind := range []string{"pending", "manifest"} {
		id := "old-" + kind
		path := scanCloudFilePath(root, id, kind)
		files := []scanCloudFile{{Path: "目录", Dir: true}, {Path: "目录/内容", FileID: 123}}
		if err := writeScanJSON(path, scanCloudManifest{Snapshot: "snap", Binding: "binding", Entries: files}); err != nil {
			t.Fatal(err)
		}
		restoreScanDetails(ctx, root, id, "other")
		if got := readScanPage(t, root, id, "other", "synced", "", "", 1); len(got.Rows) != 0 {
			t.Fatal("accepted unrelated legacy snapshot", got)
		}
		restoreScanDetails(ctx, root, id, "snap")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		restoreScanDetails(ctx, root, id, "snap")
		if got := readScanPage(t, root, id, "snap", "synced", "", "", 1); len(got.Rows) != 1 || got.Rows[0].Path != files[1].Path {
			t.Fatal("restore and cached query", got)
		}
	}
	id := "damaged"
	file := scanCloudFilePath(root, id, "manifest")
	if err := writeScanManifest(file, "snap", "binding", []scanCloudFile{{Path: "part", FileID: 1}}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("extra"); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	restoreScanDetails(ctx, root, id, "snap")
	if len(readScanPage(t, root, id, "snap", "synced", "", "", 100).Rows) != 0 {
		t.Fatal("corrupt .57 manifest rows escaped transaction")
	}
}

func TestScanDetailsLargeCachedPages(t *testing.T) {
	if testing.Short() {
		t.Skip("large detail index")
	}
	const n = 200000
	root := t.TempDir()
	err := replaceScanDetails(context.Background(), scanDetailsPath(root, "large"), scanDetailVersion{base: "snap", known: true}, func(visit func(scanCloudFile) error) error {
		for i := 0; i < n; i++ {
			f := scanCloudFile{Path: fmt.Sprintf("归档/%06d_资料", i), Size: int64(i), FileID: int64(i % 2)}
			if err := visit(f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p := readScanPage(t, root, "large", "snap", "synced", "", "归档/199990_资料", 3)
	if len(p.Rows) != 3 || p.Rows[0].Size != 199991 || p.Rows[2].Size != 199995 || p.Next != p.Rows[2].Path {
		t.Fatal(p)
	}
	p = readScanPage(t, root, "large", "snap", "unsynced", "199998_资料", "", 100)
	if len(p.Rows) != 1 || p.Rows[0].Size != 199998 || p.Next != "" {
		t.Fatal(p)
	}
}
