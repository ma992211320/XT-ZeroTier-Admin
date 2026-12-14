package drivesync

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestScanLocalReportsUnreadable(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing-target"), filepath.Join(root, "bad.txt")); err != nil {
		t.Skip("无法创建符号链接:", err)
	}
	files, _, unread, err := ScanLocal(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !unread["bad.txt"] {
		t.Fatalf("读不到的文件应记入 unreadable: unread=%v files=%+v", unread, files)
	}
	foundOK := false
	for _, f := range files {
		if f.Path == "ok.txt" {
			foundOK = true
		}
		if f.Path == "bad.txt" {
			t.Fatal("读不到的文件不应进入可同步列表")
		}
	}
	if !foundOK {
		t.Fatal("正常文件应扫到")
	}
}

func TestScanLocalSkipsTrash(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, trashDirName, "2020-01-01"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, trashDirName, "2020-01-01", "old.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _, _, err := ScanLocal(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == "keep.txt" {
			continue
		}
		t.Fatalf("垃圾箱内文件不应进入扫描: %+v", f)
	}
	if len(files) != 1 {
		t.Fatalf("只应扫到 keep.txt: %+v", files)
	}
}

func TestScanLocalWalkError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 权限在 Windows 上不可靠")
	}
	root := t.TempDir()
	sub := filepath.Join(root, "locked")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sub, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })
	_, _, _, err := ScanLocal(root, nil)
	if os.Geteuid() == 0 {
		return
	}
	if err == nil {
		t.Fatal("子目录不可读应整轮失败")
	}
}
