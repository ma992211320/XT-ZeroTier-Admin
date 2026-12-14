package store

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func commitNamed(t *testing.T, s *Store, sh *Share, p *Project, cat, name string, data []byte, overwrite bool) (string, bool) {
	t.Helper()
	id, chunks, _, err := s.InitUpload("dev1", sh.ID, p.ID, cat, name, int64(len(data)))
	if err != nil {
		t.Fatalf("InitUpload: %v", err)
	}
	for i := 0; i < chunks; i++ {
		lo := i * ChunkSize
		hi := lo + ChunkSize
		if hi > len(data) {
			hi = len(data)
		}
		if err := s.WriteChunk(id, i, bytes.NewReader(data[lo:hi])); err != nil {
			t.Fatalf("WriteChunk: %v", err)
		}
	}
	final, archived, err := s.CommitUpload(id, sh.KeepVer, overwrite)
	if err != nil {
		t.Fatalf("CommitUpload: %v", err)
	}
	return final, archived
}

func TestCommitUploadSkipsSameContent(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	dir := filepath.Join(s.root, sh.Dir, p.Dir, "初审")
	body := []byte("未改过的gbq内容")

	_, archived := commitNamed(t, s, sh, p, "初审", "送审.gbq7", body, true)
	if archived {
		t.Fatal("首次上传不应归档")
	}
	_, archived = commitNamed(t, s, sh, p, "初审", "送审.gbq7", body, true)
	if archived {
		t.Fatal("同内容再传不应进版本库")
	}
	if fileExists(filepath.Join(dir, SidecarName("送审.gbq7", 1))) {
		t.Fatal("同内容不应产生旁路")
	}
	fileID := EncodeFileID(sh.ID, p.ID, "初审", "送审.gbq7")
	vers, err := s.ListVersions(fileID)
	if err != nil || len(vers) != 0 {
		t.Fatalf("同内容不应有历史版本: %+v %v", vers, err)
	}

	_, archived = commitNamed(t, s, sh, p, "初审", "送审.gbq7", []byte("改过了"), true)
	if !archived {
		t.Fatal("内容变化应归档")
	}
	if !fileExists(filepath.Join(dir, SidecarName("送审.gbq7", 1))) {
		t.Fatal("内容变化应有旁路")
	}
	vers, err = s.ListVersions(fileID)
	if err != nil || len(vers) != 1 {
		t.Fatalf("内容变化应有 1 个历史版本: %+v %v", vers, err)
	}
}

func TestCommitUploadSkipsEmptyOverwrite(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	path := filepath.Join(s.root, sh.Dir, p.Dir, "初审", "表.xlsx")
	body := []byte("xlsx-body-not-empty")
	commitNamed(t, s, sh, p, "初审", "表.xlsx", body, true)

	_, archived := commitNamed(t, s, sh, p, "初审", "表.xlsx", nil, true)
	if archived {
		t.Fatal("空文件覆盖非空不应归档")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("空覆盖后原文件应保持: %q %v", got, err)
	}
	fileID := EncodeFileID(sh.ID, p.ID, "初审", "表.xlsx")
	vers, _ := s.ListVersions(fileID)
	if len(vers) != 0 {
		t.Fatalf("空覆盖不应进版本库: %+v", vers)
	}
}

func TestCommitUploadReplaceEmptyPlaceholder(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	path := filepath.Join(s.root, sh.Dir, p.Dir, "初审", "表.xlsx")
	_, archived := commitNamed(t, s, sh, p, "初审", "表.xlsx", nil, true)
	if archived {
		t.Fatal("新建空文件不应归档")
	}
	body := []byte("real-xlsx")
	_, archived = commitNamed(t, s, sh, p, "初审", "表.xlsx", body, true)
	if archived {
		t.Fatal("替换空占位不应把空文件送进版本库")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("替换空占位后内容不对: %q %v", got, err)
	}
	fileID := EncodeFileID(sh.ID, p.ID, "初审", "表.xlsx")
	vers, _ := s.ListVersions(fileID)
	if len(vers) != 0 {
		t.Fatalf("空占位不应进版本库: %+v", vers)
	}
	if fileExists(filepath.Join(s.root, sh.Dir, p.Dir, "初审", SidecarName("表.xlsx", 1))) {
		t.Fatal("替换空占位不应产生旁路")
	}
}

func TestScanCommitSkipsSameContent(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "智谷")
	put := func(data string) (string, bool) {
		t.Helper()
		id, chunks, _, err := s.InitScanUpload("dev", sh.ID, "", "同名.txt", int64(len(data)))
		if err != nil || chunks != 1 {
			t.Fatalf("InitScanUpload: %v chunks=%d", err, chunks)
		}
		if err := s.WriteChunk(id, 0, strings.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		name, archived, err := s.CommitUpload(id, 3, true)
		if err != nil {
			t.Fatal(err)
		}
		return name, archived
	}
	if _, archived := put("data"); archived {
		t.Fatal("扫描共享首次不应归档")
	}
	if _, archived := put("data"); archived {
		t.Fatal("扫描共享同内容不应归档")
	}
	b, err := os.ReadFile(filepath.Join(ext, "同名.txt"))
	if err != nil || string(b) != "data" {
		t.Fatalf("扫描共享内容不对: %s %v", b, err)
	}
}

func TestListDirFileCountSkipsSidecarAndActivity(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	commitNamed(t, s, sh, p, "初审", "报告.doc", []byte("v1"), true)
	commitNamed(t, s, sh, p, "初审", "报告.doc", []byte("v2x"), true)
	commitNamed(t, s, sh, p, "初审", "说明.txt", []byte("ok"), true)
	if err := s.MkdirCategory(p.ID, "初审", "", "子夹"); err != nil {
		t.Fatal(err)
	}
	id, chunks, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, "初审", "子夹", "内.txt", 2)
	if err != nil {
		t.Fatal(err)
	}
	if chunks != 1 {
		t.Fatalf("内.txt 应为 1 块，得到 %d", chunks)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader([]byte("ok"))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CommitUpload(id, sh.KeepVer, true); err != nil {
		t.Fatal(err)
	}

	root, err := s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, e := range root {
		if e.IsDir {
			got[e.Name] = e.FileCount
		}
		if e.Name == ActivityLogName {
			t.Fatal("根列表不应出现操作记录")
		}
	}
	if got["初审"] != 3 {
		t.Fatalf("初审可见文件应为 3（含子夹，不含旁路），得到 %v", got)
	}
	if got["终审"] != 0 {
		t.Fatalf("空的终审应为 0，得到 %v", got)
	}

	layer, err := s.ListDir(p.ID, "初审", "")
	if err != nil {
		t.Fatal(err)
	}
	var files, emptyDir int
	for _, e := range layer {
		if e.IsDir && e.Name == "子夹" {
			emptyDir = e.FileCount
		}
		if !e.IsDir {
			files++
			if e.Name == "报告(1).doc" {
				t.Fatal("列表不应出现旁路")
			}
		}
	}
	if files != 2 || emptyDir != 1 {
		t.Fatalf("分类层 files=%d 子夹FileCount=%d", files, emptyDir)
	}
}

func TestInitUploadAtSumSkipsSameHash(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	body := []byte("same-bytes")
	commitNamed(t, s, sh, p, "初审", "报告.doc", body, true)
	path := filepath.Join(s.root, sh.Dir, p.Dir, "初审", "报告.doc")
	sum, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	id, chunks, received, skipped, err := s.InitUploadAtSum("dev1", sh.ID, p.ID, "初审", "", "报告.doc", int64(len(body)), sum)
	if err != nil {
		t.Fatal(err)
	}
	if !skipped || id != "" || chunks != 0 || len(received) != 0 {
		t.Fatalf("相同内容应跳过: id=%s chunks=%d skipped=%v received=%v", id, chunks, skipped, received)
	}
	id, _, _, skipped, err = s.InitUploadAtSum("dev1", sh.ID, p.ID, "初审", "", "报告.doc", int64(len(body))+1, sum)
	if err != nil {
		t.Fatal(err)
	}
	if skipped || id == "" {
		t.Fatal("大小不同不应跳过")
	}
}
