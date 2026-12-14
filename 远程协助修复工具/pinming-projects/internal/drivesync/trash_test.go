package drivesync

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrashMove(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "sub", "a.txt")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := TrashMove(root, "sub/a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("源文件应已移走")
	}
	day := time.Now().Format("2006-01-02")
	dest := filepath.Join(root, trashDirName, day, "sub", "a.txt")
	b, err := os.ReadFile(dest)
	if err != nil || string(b) != "one" {
		t.Fatalf("应在垃圾箱: %v %q", err, b)
	}

	if err := os.WriteFile(src, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := TrashMove(root, "sub/a.txt"); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(filepath.Dir(dest))
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) < 2 {
		t.Fatalf("同名应追加时间戳，得到 %d 个", len(ents))
	}
}

func TestPurgeOldTrash(t *testing.T) {
	root := t.TempDir()
	oldDir := filepath.Join(root, trashDirName, "2000-01-01")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "gone.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	keepDir := filepath.Join(root, trashDirName, today)
	if err := os.MkdirAll(keepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keepDir, "keep.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	PurgeOldTrash(root)
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatal("超过 30 天的垃圾箱日期目录应清掉")
	}
	if _, err := os.Stat(filepath.Join(keepDir, "keep.txt")); err != nil {
		t.Fatal("当天垃圾箱应保留")
	}
}
