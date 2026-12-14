package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustScanShare(t *testing.T, s *Store, name string) (*Share, string) {
	t.Helper()
	ext := t.TempDir()
	if err := os.WriteFile(filepath.Join(ext, "已有.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(ext, "扫描文件"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ext, "扫描文件", "合同.pdf"), []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh, err := s.CreateScanShare(name, ext)
	if err != nil {
		t.Fatalf("CreateScanShare: %v", err)
	}
	return sh, ext
}

func TestCreateScanShareKeepsExternal(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "智谷扫描文件")
	if !sh.IsScan() || sh.ExternalPath != ext {
		t.Fatalf("绑定不对: %+v", sh)
	}
	if _, err := os.Stat(filepath.Join(s.Root(), sh.Dir)); err == nil {
		t.Fatal("不该在项目库下建扫描业务目录")
	}
	b, err := os.ReadFile(filepath.Join(ext, "已有.txt"))
	if err != nil || string(b) != "old" {
		t.Fatalf("原文件被改了: %s %v", b, err)
	}
}

func TestCreateScanShareRejectsProjectRootAndDup(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateScanShare("坏", s.Root()); err == nil {
		t.Fatal("不应绑定项目库")
	}
	inside := filepath.Join(s.Root(), "子")
	_ = os.MkdirAll(inside, 0o755)
	if _, err := s.CreateScanShare("坏2", inside); err == nil {
		t.Fatal("不应绑定项目库内部")
	}
	sh, ext := mustScanShare(t, s, "智谷")
	if _, err := s.CreateScanShare("智谷", t.TempDir()); err != ErrExists {
		t.Fatalf("同名应拒绝: %v", err)
	}
	if _, err := s.CreateScanShare("另一名", ext); err == nil {
		t.Fatal("同一路径不应绑两次")
	}
	if _, err := s.CreateProject(sh.ID, "项目", nil, "测"); err != ErrScanShare {
		t.Fatalf("扫描共享不能建项目: %v", err)
	}
}

func TestScanListMkdirRenameRemove(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "智谷扫描文件")

	ents, err := s.ListScan(sh.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 2 {
		t.Fatalf("根目录应有 2 项，得到 %d", len(ents))
	}
	for _, e := range ents {
		if e.IsDir && e.Name == "扫描文件" && e.FileCount != 1 {
			t.Fatalf("扫描文件夹应计 1 个文件，得到 %d", e.FileCount)
		}
	}

	if err := s.MkdirScan(sh.ID, "", "合同存档"); err != nil {
		t.Fatal(err)
	}
	ents, err = s.ListScan(sh.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir && e.Name == "合同存档" && e.FileCount != 0 {
			t.Fatalf("空扫描夹应为 0，得到 %d", e.FileCount)
		}
	}
	if err := s.MkdirScan(sh.ID, "合同存档", "下级"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ext, "合同存档", "下级", "内.pdf"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ents, err = s.ListScan(sh.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir && e.Name == "合同存档" && e.FileCount != 1 {
			t.Fatalf("下级文件应计入扫描夹，得到 %d", e.FileCount)
		}
	}
	if err := os.Remove(filepath.Join(ext, "合同存档", "下级", "内.pdf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ext, "合同存档", "下级")); err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirScan(sh.ID, "", ".."); err == nil {
		t.Fatal("应拒绝穿越")
	}
	if err := os.WriteFile(filepath.Join(ext, "合同存档", "a.pdf"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := s.RenameScan(sh.ID, "合同存档", "a.pdf", "b.pdf"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ext, "合同存档", "b.pdf")); err != nil {
		t.Fatal(err)
	}

	id := EncodeScanID(sh.ID, "合同存档")
	if err := s.RemoveScan(id); err != ErrDirNotEmpty {
		t.Fatalf("非空目录应拒绝: %v", err)
	}
	fileID := EncodeScanID(sh.ID, "合同存档/b.pdf")
	if err := s.RemoveScan(fileID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveScan(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ext, "合同存档")); !os.IsNotExist(err) {
		t.Fatal("空目录应已删")
	}

	// 解绑不删盘
	if err := s.DeleteShare(sh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ext, "已有.txt")); err != nil {
		t.Fatal("解绑不该删外部文件")
	}
}

func TestScanPathTraversal(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustScanShare(t, s, "智谷")
	for _, rel := range []string{"..", "../x", "a/../../x", `_系统`} {
		if _, _, err := s.ResolveScan(sh.ID, rel); err == nil {
			t.Errorf("应拒绝 %q", rel)
		}
	}
}

func TestScanFolderCountCachesAndInvalidates(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "公司资料")
	const folder = "扫描文件"
	ctx := context.Background()
	for _, name := range []string{"下一级", SysDir} {
		path := filepath.Join(ext, folder, name)
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "a.txt"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wantCount := func(path string, want int) {
		t.Helper()
		if got, err := s.CountScanFolder(ctx, sh.ID, path); err != nil || got != want {
			t.Fatalf("CountScanFolder(%q) = %d, %v; want %d", path, got, err, want)
		}
	}
	wantCount(folder, 2)
	if err := os.WriteFile(filepath.Join(ext, folder, "外部增加.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wantCount("./"+folder, 2)
	if err := s.RemoveScan(EncodeScanID(sh.ID, folder+"/合同.pdf")); err != nil {
		t.Fatal(err)
	}
	wantCount(folder, 2)
	if err := s.RemoveScan(EncodeScanID(sh.ID, folder+"/外部增加.txt")); err != nil {
		t.Fatal(err)
	}
	wantCount(folder, 1)

	s.scanCounts.walk <- struct{}{}
	defer func() { <-s.scanCounts.walk }()
	wait, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := s.CountScanFolder(wait, sh.ID, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued count should honor cancellation: %v", err)
	}
}

func TestScanFolderCountRejectsInvalidPaths(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "公司资料")
	for _, path := range []string{"../外部", "已有.txt", "不存在"} {
		if _, err := s.CountScanFolder(context.Background(), sh.ID, path); err == nil {
			t.Errorf("CountScanFolder accepted %q", path)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(ext, "外部链接")); err != nil {
		t.Skipf("cannot create directory symlink: %v", err)
	}
	if _, err := s.CountScanFolder(context.Background(), sh.ID, "外部链接"); err == nil {
		t.Error("CountScanFolder accepted a symlink outside the share")
	}
}

func TestScanRenameShareDoesNotMoveExternal(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "旧名")
	got, err := s.RenameShare(sh.ID, "新名")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "新名" || got.ExternalPath != ext {
		t.Fatalf("改名不应搬外部路径: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(ext, "已有.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestScanUploadCommit(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "智谷")
	id, chunks, _, err := s.InitScanUpload("dev", sh.ID, "", "新文件.txt", 4)
	if err != nil || chunks != 1 {
		t.Fatalf("InitScanUpload: %v chunks=%d", err, chunks)
	}
	if err := s.WriteChunk(id, 0, strings.NewReader("data")); err != nil {
		t.Fatal(err)
	}
	name, archived, err := s.CommitUpload(id, 3, false)
	if err != nil || name != "新文件.txt" || archived {
		t.Fatalf("Commit: name=%s archived=%v err=%v", name, archived, err)
	}
	b, err := os.ReadFile(filepath.Join(ext, "新文件.txt"))
	if err != nil || string(b) != "data" {
		t.Fatalf("落盘不对: %s %v", b, err)
	}
}

func TestRebindScanShare(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustScanShare(t, s, "智谷")
	next := t.TempDir()
	got, err := s.RebindScanShare(sh.ID, next)
	if err != nil || got.ExternalPath != next {
		t.Fatalf("rebind: %+v %v", got, err)
	}
}

func TestScanIDRoundTrip(t *testing.T) {
	id := EncodeScanID("abc", "扫描文件/合同.pdf")
	sid, rel, ok := DecodeScanID(id)
	if !ok || sid != "abc" || rel != "扫描文件/合同.pdf" {
		t.Fatalf("roundtrip %q %q %v", sid, rel, ok)
	}
	if _, _, _, _, _, err := DecodeFileID(id); err == nil {
		t.Fatal("扫描句柄不应被当成项目文件句柄")
	}
}
