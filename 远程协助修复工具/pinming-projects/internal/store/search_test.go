package store

import (
	"bytes"
	"testing"
)

func putProjectFile(t *testing.T, s *Store, sh *Share, p *Project, cat, rel, name string, data []byte) {
	t.Helper()
	id, _, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, cat, rel, name, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CommitUpload(id, 3, true); err != nil {
		t.Fatal(err)
	}
}

func TestSearchDirFindsNestedFile(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	if err := s.MkdirCategory(p.ID, "初审", "", "结算资料"); err != nil {
		t.Fatal(err)
	}
	putProjectFile(t, s, sh, p, "初审", "结算资料", "招标协议.docx", []byte("old"))
	putProjectFile(t, s, sh, p, "终审", "", "无关.txt", []byte("x"))

	hits, err := s.SearchDir(p.ID, "", "", "协议")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Name != "招标协议.docx" || hits[0].RelPath != "初审/结算资料" || hits[0].IsDir {
		t.Fatalf("项目根搜索应找到下级文件: %+v", hits)
	}
	ref, err := s.ResolveFile(hits[0].ID)
	if err != nil || ref.Category != "初审" || ref.RelDir != "结算资料" || ref.Name != "招标协议.docx" {
		t.Fatalf("搜索结果句柄: %+v %v", ref, err)
	}

	inCat, err := s.SearchDir(p.ID, "初审", "", "协议")
	if err != nil {
		t.Fatal(err)
	}
	if len(inCat) != 1 || inCat[0].RelPath != "结算资料" {
		t.Fatalf("分类内搜索 RelPath: %+v", inCat)
	}

	inSub, err := s.SearchDir(p.ID, "初审", "结算资料", "协议")
	if err != nil {
		t.Fatal(err)
	}
	if len(inSub) != 1 || inSub[0].RelPath != "" || inSub[0].Name != "招标协议.docx" {
		t.Fatalf("当前层命中不应带路径: %+v", inSub)
	}

	emptyQ, err := s.SearchDir(p.ID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	layer, err := s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyQ) != len(layer) {
		t.Fatalf("空关键词应等于 ListDir: %d vs %d", len(emptyQ), len(layer))
	}

	miss, err := s.SearchDir(p.ID, "", "", "不存在的文件名xyz")
	if err != nil || len(miss) != 0 {
		t.Fatalf("无命中应空列表: %+v %v", miss, err)
	}
}

func TestSearchDirSkipsSidecarAndActivityLog(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	putProjectFile(t, s, sh, p, "初审", "", "报告.doc", []byte("v1"))
	putProjectFile(t, s, sh, p, "初审", "", "报告.doc", []byte("v22"))

	hits, err := s.SearchDir(p.ID, "", "", "报告")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		if h.Name == ActivityLogName {
			t.Fatalf("搜索不应出现操作记录: %+v", hits)
		}
		if _, _, ok := ParseSidecar(h.Name); ok {
			t.Fatalf("搜索不应出现旁路: %+v", hits)
		}
	}
	if len(hits) != 1 || hits[0].Name != "报告.doc" || hits[0].RelPath != "初审" {
		t.Fatalf("搜索应只有最新原名: %+v", hits)
	}

	logHits, err := s.SearchDir(p.ID, "", "", "操作记录")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range logHits {
		if h.Name == ActivityLogName {
			t.Fatal("操作记录.txt 不应被搜索到")
		}
	}
}

func TestSearchScanFindsNested(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustScanShare(t, s, "智谷扫描文件")
	hits, err := s.SearchScan(sh.ID, "", "合同")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Name != "合同.pdf" || hits[0].RelPath != "扫描文件" || hits[0].IsDir {
		t.Fatalf("扫描搜索应找到下级文件: %+v", hits)
	}
	inDir, err := s.SearchScan(sh.ID, "扫描文件", "合同")
	if err != nil {
		t.Fatal(err)
	}
	if len(inDir) != 1 || inDir[0].RelPath != "" {
		t.Fatalf("当前扫描目录命中: %+v", inDir)
	}
}
