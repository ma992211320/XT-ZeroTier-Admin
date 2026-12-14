package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeRel(t *testing.T, dir, rel, data string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func collectZip(t *testing.T, walk func(func(string, string, int64) error) error) map[string]int64 {
	t.Helper()
	got := map[string]int64{}
	err := walk(func(rel, full string, size int64) error {
		if full == "" {
			t.Fatal("磁盘路径为空")
		}
		got[rel] = size
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func wantKeys(t *testing.T, got map[string]int64, want map[string]int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("条目数 %d，期望 %d：%v", len(got), len(want), got)
	}
	for k, n := range want {
		if got[k] != n {
			t.Fatalf("缺少或大小不对 %s=%d，实际 %v", k, n, got)
		}
	}
}

func TestWalkProjectScope(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	base := filepath.Join(s.Root(), sh.Dir, p.Dir)
	writeRel(t, base, "说明.txt", "root")
	writeRel(t, base, "初审/a.txt", "aaa")
	writeRel(t, base, "初审/其他/x.txt", "xxxx")
	writeRel(t, base, "初审/结算资料/b.txt", "bb")
	writeRel(t, base, "初审/结算资料/合同/d.txt", "dddd")
	writeRel(t, base, "终审/c.txt", "ccccc")

	whole := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "", "", nil, fn)
	})
	wantKeys(t, whole, map[string]int64{
		"说明.txt": 4, "初审/a.txt": 3, "初审/其他/x.txt": 4,
		"初审/结算资料/b.txt": 2, "初审/结算资料/合同/d.txt": 4, "终审/c.txt": 5,
	})

	legacy := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProject(p.ID, []string{"初审"}, fn)
	})
	scopedCat := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "初审", "", nil, fn)
	})
	wantKeys(t, scopedCat, legacy)

	sub := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "初审", "结算资料", nil, fn)
	})
	wantKeys(t, sub, map[string]int64{"b.txt": 2, "合同/d.txt": 4})

	catRoot := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "初审", ".", nil, fn)
	})
	wantKeys(t, catRoot, map[string]int64{
		"a.txt": 3, "其他/x.txt": 4, "结算资料/b.txt": 2, "结算资料/合同/d.txt": 4,
	})

	idA := EncodeFileID(sh.ID, p.ID, "初审", "a.txt")
	idC := EncodeFileID(sh.ID, p.ID, "终审", "c.txt")
	two := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "初审", "结算资料", []string{idA, idC}, fn)
	})
	wantKeys(t, two, map[string]int64{"初审/a.txt": 3, "终审/c.txt": 5})

	idB := EncodeFileIDAt(sh.ID, p.ID, "初审", "结算资料", "b.txt")
	idD := EncodeFileIDAt(sh.ID, p.ID, "初审", "结算资料/合同", "d.txt")
	same := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "", "", []string{idB, idD}, fn)
	})
	wantKeys(t, same, map[string]int64{"b.txt": 2, "合同/d.txt": 4})

	dirID := EncodeFileIDAt(sh.ID, p.ID, "初审", "结算资料", ".")
	folder := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkProjectScope(p.ID, "", "", []string{dirID}, fn)
	})
	wantKeys(t, folder, map[string]int64{"b.txt": 2, "合同/d.txt": 4})

	if err := s.WalkProjectScope(p.ID, "初审", "../终审", nil, func(string, string, int64) error { return nil }); err == nil {
		t.Fatal("越界路径应拒绝")
	}

	sh2, err := s.CreateShare("另一家", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := s.CreateProject(sh2.ID, "别的项目", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	writeRel(t, filepath.Join(s.Root(), sh2.Dir, p2.Dir), "初审/z.txt", "z")
	foreign := EncodeFileID(sh2.ID, p2.ID, "初审", "z.txt")
	err = s.WalkProjectScope(p.ID, "", "", []string{foreign}, func(string, string, int64) error { return nil })
	if !errors.Is(err, ErrBadFileID) {
		t.Fatalf("别的项目应拒绝，得到 %v", err)
	}
}

func TestWalkScanScopeSelection(t *testing.T) {
	s := newTestStore(t)
	ext := t.TempDir()
	writeRel(t, ext, "甲/a.txt", "aa")
	writeRel(t, ext, "乙/b.txt", "bbb")
	writeRel(t, ext, "丙/c.txt", "c")
	sh, err := s.CreateScanShare("扫描", ext)
	if err != nil {
		t.Fatal(err)
	}
	idA := EncodeScanID(sh.ID, "甲/a.txt")
	idB := EncodeScanID(sh.ID, "乙/b.txt")
	two := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkScanScope(sh.ID, "", []string{idA, idB}, fn)
	})
	wantKeys(t, two, map[string]int64{"甲/a.txt": 2, "乙/b.txt": 3})

	dirID := EncodeScanID(sh.ID, "丙")
	folder := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkScanScope(sh.ID, "", []string{dirID}, fn)
	})
	wantKeys(t, folder, map[string]int64{"c.txt": 1})

	all := collectZip(t, func(fn func(string, string, int64) error) error {
		return s.WalkScanScope(sh.ID, "", nil, fn)
	})
	if all["甲/a.txt"] != 2 || all["丙/c.txt"] != 1 {
		t.Fatalf("不带句柄应遍历整个扫描根：%v", all)
	}
}
