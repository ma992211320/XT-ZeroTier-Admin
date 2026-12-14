//go:build unix || windows

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanSyncBindingDetectsSamePathRootReplacement(t *testing.T) {
	s := newTestStore(t)
	base := t.TempDir()
	root := filepath.Join(base, "current")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	sh, err := s.CreateScanShare("绑定测试", root)
	if err != nil {
		t.Fatal(err)
	}
	readBinding := func() string {
		t.Helper()
		list, binding, err := s.ListScanSyncMetadata(context.Background(), sh.ID, "")
		if err != nil || len(list) != 0 || len(binding) != 64 {
			t.Fatalf("listing=%v binding=%q error=%v", list, binding, err)
		}
		return binding
	}
	before := readBinding()
	if again := readBinding(); again != before {
		t.Fatalf("same directory changed binding: %s to %s", before, again)
	}
	if err := os.Rename(root, filepath.Join(base, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if after := readBinding(); after == before {
		t.Fatalf("same path after directory replacement retained binding %s", after)
	}
}
