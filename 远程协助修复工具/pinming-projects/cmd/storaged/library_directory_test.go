package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryDirectory(t *testing.T) {
	library := t.TempDir()
	directory := filepath.Join(library, "2-公司乙项目资料", "结算审核", "多层项目")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	volumeRoot := filepath.VolumeName(library) + string(filepath.Separator)
	for _, root := range []string{library, volumeRoot} {
		rel, err := filepath.Rel(root, directory)
		if err != nil {
			t.Fatal(err)
		}
		got, err := libraryDirectory(root, filepath.ToSlash(rel))
		if err != nil || got != directory {
			t.Errorf("root %q: got %q, %v; want %q", root, got, err, directory)
		}
	}
	for _, rel := range []string{"", ".", "../项目", directory} {
		if _, err := libraryDirectory(library, rel); err == nil || err.Error() != "路径不在项目库内" {
			t.Errorf("unexpected result for %q: %v", rel, err)
		}
	}
	if _, err := libraryDirectory(library, "不存在的项目"); err == nil || !strings.Contains(err.Error(), "目录不存在") {
		t.Errorf("missing directory: %v", err)
	}
}
