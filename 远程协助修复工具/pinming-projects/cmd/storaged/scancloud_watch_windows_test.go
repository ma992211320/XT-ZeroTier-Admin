package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsScanWatchReportsNestedWrite(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sub")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	w := openScanChangeWatch(root)
	if w == nil {
		t.Fatal("local temp folder did not accept recursive change notification")
	}
	defer w.close()
	if changed, err := w.changed(); err != nil || changed {
		t.Fatalf("fresh watch %v %v", changed, err)
	}
	for _, text := range []string{"one", "longer"} {
		if err := os.WriteFile(filepath.Join(dir, "file"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		until := time.Now().Add(3 * time.Second)
		for {
			changed, err := w.changed()
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				break
			}
			if time.Now().After(until) {
				t.Fatal("no notification after nested file change")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
