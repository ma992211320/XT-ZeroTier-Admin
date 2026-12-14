package scansync

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalFolderOpensOnlyExistingSyncDirectories(t *testing.T) {
	dir, err := ValidateLocalDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	subfolder := filepath.Join(dir, "档案 2026", "合同")
	if err := os.MkdirAll(subfolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "档案 2026", "记录.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{LocalDir: dir, Rules: map[string]bool{"档案 2026": true}}
	if got, err := cfg.LocalFolder("档案 2026/合同"); err != nil || got != subfolder {
		t.Fatalf("local folder = %q, %v; want %q", got, err, subfolder)
	}
	if _, err := cfg.LocalFolder("档案 2026/未下载"); err == nil || !strings.Contains(err.Error(), "等待同步") {
		t.Fatalf("missing folder returned %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "档案 2026", "未下载")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening a missing folder must leave it absent, got %v", err)
	}
	for _, path := range []string{"../", "档案 2026/记录.txt", ""} {
		if _, err := cfg.LocalFolder(path); err == nil {
			t.Fatalf("unexpectedly opened %q", path)
		}
	}
	cfg.Rules["档案 2026/合同"] = false
	if _, err := cfg.LocalFolder("档案 2026/合同"); err == nil {
		t.Fatal("opened an excluded folder")
	}
	cfg.Rules[""] = true
	if got, err := cfg.LocalFolder(""); err != nil || got != dir {
		t.Fatalf("sync root = %q, %v; want %q", got, err, dir)
	}
	t.Run("redirected directory", func(t *testing.T) {
		if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link")); err != nil {
			t.Skipf("cannot create directory symlinks: %v", err)
		}
		if _, err := cfg.LocalFolder("link"); err == nil {
			t.Fatal("opened a redirected folder")
		}
	})
}

func TestLocalFileStatusReportsPresenceWithoutSyncRules(t *testing.T) {
	dir, err := ValidateLocalDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "报告.txt"), []byte("本机文件"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "目录"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"报告.txt": "local", "目录/未下载.txt": "missing", "缺少目录/文件.txt": "missing", "目录": "unavailable", "../其他.txt": "unavailable"}
	paths := make([]string, 0, len(want))
	for path := range want {
		paths = append(paths, path)
	}
	cfg := Config{LocalDir: dir}
	for path, status := range cfg.LocalFileStatus(paths) {
		if status != want[path] {
			t.Errorf("%q status = %q, want %q", path, status, want[path])
		}
	}
	if got := (Config{}).LocalFileStatus([]string{"报告.txt"})["报告.txt"]; got != "unset" {
		t.Fatalf("unconfigured status = %q", got)
	}
}

func TestLocalFilePathUsesOnlyRegularFilesInSyncDirectory(t *testing.T) {
	dir, err := ValidateLocalDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	localDir := filepath.Join(dir, "档案 2026")
	if err := os.Mkdir(localDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(localDir, "合同 1.txt")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{LocalDir: dir, FileRules: map[string]bool{"档案 2026/合同 1.txt": false}}
	if got := cfg.LocalFilePath("档案 2026/合同 1.txt"); got != path {
		t.Fatalf("retained local file = %q, want %q", got, path)
	}
	for _, rel := range []string{"", "档案 2026", "档案 2026/未下载.txt", "../文件.txt", path} {
		if got := cfg.LocalFilePath(rel); got != "" {
			t.Fatalf("local path for %q resolved to %q", rel, got)
		}
	}
	t.Run("links", func(t *testing.T) {
		if err := os.Symlink(path, filepath.Join(dir, "文件链接.txt")); err != nil {
			t.Skipf("cannot create symlinks: %v", err)
		}
		if err := os.Symlink(localDir, filepath.Join(dir, "目录链接")); err != nil {
			t.Skipf("cannot create directory symlinks: %v", err)
		}
		for _, rel := range []string{"文件链接.txt", "目录链接/合同 1.txt"} {
			if got := cfg.LocalFilePath(rel); got != "" {
				t.Fatalf("linked path %q resolved to %q", rel, got)
			}
		}
	})
}
