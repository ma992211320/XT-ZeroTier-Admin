//go:build unix || windows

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

func TestScanSyncVisitAcrossBatches(t *testing.T) {
	st := newTestStore(t)
	sh, root := mustScanShare(t, st, "清单测试")
	d := filepath.Join(root, "nested")
	if err := os.MkdirAll(filepath.Join(d, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 513; i++ {
		if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("%d.txt", i)), []byte{42}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(d, "x"+scanTmpSuffix), []byte{42}, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rows, binding, err := st.ListScanSyncMetadata(ctx, sh.ID, "./nested")
	if err != nil || len(rows) != 514 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	byName := map[string]ScanEntry{}
	for _, row := range rows {
		byName[row.Name] = row
	}
	sawFile, sawDir := 0, 0
	after, err := st.VisitScanSyncMetadata(ctx, sh.ID, "./nested", binding, func(e ScanSyncEntry) error {
		legacy, ok := byName[e.Name]
		if !ok || e.Path != "nested/"+e.Name || legacy.ID != EncodeScanID(sh.ID, e.Path) || legacy.ModTime != e.ModTime.UTC().Format(time.RFC3339Nano) || legacy.IsDir != e.IsDir || legacy.Size != e.Size {
			t.Fatalf("metadata mismatch for %q", e.Name)
		}
		delete(byName, e.Name)
		if e.IsDir {
			if e.Name != "child" || e.Size != 0 {
				t.Fatal(e)
			}
			sawDir++
		} else {
			if e.Size != 1 {
				t.Fatal(e)
			}
			sawFile++
		}
		return nil
	})
	if err != nil || after != binding || len(byName) != 0 || sawFile != 513 || sawDir != 1 {
		t.Fatalf("visited %d files %d dirs, error=%v", sawFile, sawDir, err)
	}
}

func TestScanSyncVisitStopsBeforeInvalidBindingAndOnError(t *testing.T) {
	st := newTestStore(t)
	sh, _ := mustScanShare(t, st, "访问测试")
	ctx := context.Background()
	stop := errors.New("stop")
	n := 0
	visit := func(ScanSyncEntry) error { n++; return stop }
	if b, err := st.VisitScanSyncMetadata(ctx, sh.ID, "", "wrong-root", visit); err == nil || b != "" || n != 0 {
		t.Fatalf("unexpected visit for different binding: %d, %q, %v", n, b, err)
	}
	if b, err := st.VisitScanSyncMetadata(ctx, sh.ID, "../", "", visit); err == nil || b != "" || n != 0 {
		t.Fatalf("unexpected visit for invalid path: %d, %q, %v", n, b, err)
	}
	if b, err := st.VisitScanSyncMetadata(ctx, sh.ID, "", "", visit); !errors.Is(err, stop) || b != "" || n != 1 {
		t.Fatalf("visit did not stop after callback error: %d, %q, %v", n, b, err)
	}
}
