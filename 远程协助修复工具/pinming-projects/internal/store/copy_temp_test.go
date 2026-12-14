package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyLeavesUserPartFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "资料")
	if err := os.WriteFile(src, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".part", []byte("user-data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst + ".part")
	if err != nil || string(b) != "user-data" {
		t.Fatalf("user file overwritten: %q %v", b, err)
	}
	for _, n := range []string{"资料.part", ".xt-project-copy-note.part"} {
		if IsCopyTemp(n) {
			t.Fatal(n)
		}
	}
	if !IsCopyTemp(".xt-project-copy-0123456789abcdef.part") {
		t.Fatal("internal copy staging name not recognized")
	}
}
