package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCategoryTreeUploadListAndWalk(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)

	if err := s.MkdirCategory(p.ID, "初审", "", "结算资料"); err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirCategory(p.ID, "初审", "结算资料", "合同"); err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirCategory(p.ID, "初审", "", "结算资料"); err != ErrExists {
		t.Fatalf("重复建夹应 ErrExists，得到 %v", err)
	}

	root, err := s.ListDir(p.ID, "初审", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(root) != 1 || !root[0].IsDir || root[0].Name != "结算资料" {
		t.Fatalf("分类根应只有结算资料夹: %+v", root)
	}

	data := []byte("hello-pdf")
	id, chunks, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, "初审", "结算资料", "a.pdf", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if chunks != 1 {
		t.Fatalf("chunks=%d", chunks)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	name, _, err := s.CommitUpload(id, 3, true)
	if err != nil || name != "a.pdf" {
		t.Fatalf("CommitUpload: %s %v", name, err)
	}

	layer, err := s.ListDir(p.ID, "初审", "结算资料")
	if err != nil {
		t.Fatal(err)
	}
	var sawFile, sawDir bool
	for _, e := range layer {
		if e.IsDir && e.Name == "合同" {
			sawDir = true
		}
		if !e.IsDir && e.Name == "a.pdf" {
			sawFile = true
			ref, err := s.ResolveFile(e.ID)
			if err != nil || ref.RelDir != "结算资料" {
				t.Fatalf("子目录文件句柄: %+v %v", ref, err)
			}
		}
	}
	if !sawFile || !sawDir {
		t.Fatalf("结算资料层应有 a.pdf 和 合同: %+v", layer)
	}

	oldID := EncodeFileID(sh.ID, p.ID, "初审", "旧根.txt")
	if err := os.WriteFile(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "旧根.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref, err := s.ResolveFile(oldID)
	if err != nil || ref.RelDir != "" || ref.Name != "旧根.txt" {
		t.Fatalf("旧四段句柄: %+v %v", ref, err)
	}

	var walked []string
	if err := s.WalkProject(p.ID, []string{"初审"}, func(rel, _ string, _ int64) error {
		walked = append(walked, rel)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"初审/结算资料/a.pdf": true, "初审/旧根.txt": true}
	for _, r := range walked {
		delete(want, r)
	}
	if len(want) != 0 {
		t.Fatalf("WalkProject 漏了 %v，实际 %v", want, walked)
	}
}

func TestProjectRootFilesAndFolders(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)

	if err := s.AddCategory(p.ID, "自定义夹"); err != nil {
		t.Fatal(err)
	}
	p, err := s.ProjectByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !containsString(p.Categories, "自定义夹") {
		t.Fatalf("应写入项目分类: %v", p.Categories)
	}

	data := []byte("root-file")
	id, _, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, "", "", "说明.txt", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CommitUpload(id, 3, true); err != nil {
		t.Fatal(err)
	}

	root, err := s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var sawDir, sawFile bool
	var dirID, fileID string
	for _, e := range root {
		if e.IsDir && e.Name == "自定义夹" {
			sawDir = true
			dirID = e.ID
		}
		if !e.IsDir && e.Name == "说明.txt" {
			sawFile = true
			fileID = e.ID
			ref, err := s.ResolveFile(e.ID)
			if err != nil || ref.Category != "" || ref.Name != "说明.txt" {
				t.Fatalf("根文件句柄: %+v %v", ref, err)
			}
		}
	}
	if !sawDir || !sawFile {
		t.Fatalf("项目根应有自定义夹和说明.txt: %+v", root)
	}

	if _, _, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, "", "", "自定义夹", 4); err == nil {
		t.Fatal("与文件夹同名的文件应拒绝")
	}
	if err := s.MkdirCategory(p.ID, "", "", "说明.txt"); err == nil {
		t.Fatal("与文件同名的文件夹应拒绝")
	}

	if err := os.WriteFile(filepath.Join(s.root, sh.Dir, p.Dir, "自定义夹", "内.txt"), []byte("in"), 0o644); err != nil {
		t.Fatal(err)
	}
	var walked []string
	if err := s.WalkProject(p.ID, nil, func(rel, _ string, _ int64) error {
		walked = append(walked, rel)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !containsString(walked, "说明.txt") || !containsString(walked, "自定义夹/内.txt") {
		t.Fatalf("整项目打包应含根文件和分类内文件: %v", walked)
	}
	if err := s.DeleteFile(dirID, "张三", "d1"); err != nil {
		t.Fatal(err)
	}
	p, _ = s.ProjectByID(p.ID)
	if containsString(p.Categories, "自定义夹") {
		t.Fatal("删分类后应从项目分类去掉")
	}
	items := s.ListRecycle()
	if len(items) != 1 || !items[0].IsDir || items[0].Name != "自定义夹" {
		t.Fatalf("整夹应进回收站: %+v", items)
	}

	if err := s.DeleteFile(fileID, "张三", "d1"); err != nil {
		t.Fatal(err)
	}
	root, err = s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range root {
		if e.Name == "说明.txt" || e.Name == "自定义夹" {
			t.Fatalf("删除后不应还在根目录: %+v", root)
		}
	}
}

func TestRenameEntryFileFolderAndVersions(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)

	put := func(cat, rel, name string, data []byte, overwrite bool) {
		t.Helper()
		id, _, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, cat, rel, name, int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.WriteChunk(id, 0, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.CommitUpload(id, 3, overwrite); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.MkdirCategory(p.ID, "初审", "", "结算资料"); err != nil {
		t.Fatal(err)
	}
	put("初审", "结算资料", "a.pdf", []byte("v1"), false)
	put("初审", "结算资料", "a.pdf", []byte("v2"), true)

	layer, err := s.ListDir(p.ID, "初审", "结算资料")
	if err != nil {
		t.Fatal(err)
	}
	var fileID, subDirID string
	for _, e := range layer {
		if e.Name == "a.pdf" {
			fileID = e.ID
		}
	}
	if fileID == "" {
		t.Fatal("没有 a.pdf")
	}
	vers, err := s.ListVersions(fileID)
	if err != nil || len(vers) < 1 {
		t.Fatalf("覆盖后应有历史版本: %v %+v", err, vers)
	}
	if err := s.RenameEntry(fileID, "b.pdf"); err != nil {
		t.Fatal(err)
	}
	layer, err = s.ListDir(p.ID, "初审", "结算资料")
	if err != nil {
		t.Fatal(err)
	}
	var newFileID string
	for _, e := range layer {
		if e.Name == "b.pdf" {
			newFileID = e.ID
		}
		if e.Name == "a.pdf" {
			t.Fatal("旧文件名还在")
		}
	}
	if newFileID == "" {
		t.Fatal("改名后应出现 b.pdf")
	}
	vers, err = s.ListVersions(newFileID)
	if err != nil || len(vers) < 1 {
		t.Fatalf("改名后版本应跟着走: %v %+v", err, vers)
	}

	root, err := s.ListDir(p.ID, "初审", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range root {
		if e.IsDir && e.Name == "结算资料" {
			subDirID = e.ID
		}
	}
	if subDirID == "" {
		t.Fatal("没有结算资料夹")
	}
	if err := s.RenameEntry(subDirID, "合同资料"); err != nil {
		t.Fatal(err)
	}
	root, err = s.ListDir(p.ID, "初审", "")
	if err != nil {
		t.Fatal(err)
	}
	var sawNew bool
	for _, e := range root {
		if e.Name == "结算资料" {
			t.Fatal("子夹旧名还在")
		}
		if e.IsDir && e.Name == "合同资料" {
			sawNew = true
		}
	}
	if !sawNew {
		t.Fatal("子夹应改名为合同资料")
	}
	inner, err := s.ListDir(p.ID, "初审", "合同资料")
	if err != nil {
		t.Fatal(err)
	}
	var renamedFile string
	for _, e := range inner {
		if e.Name == "b.pdf" {
			renamedFile = e.ID
		}
	}
	if renamedFile == "" {
		t.Fatal("子夹改名后文件应还在")
	}
	vers, err = s.ListVersions(renamedFile)
	if err != nil || len(vers) < 1 {
		t.Fatalf("子夹改名后版本应还在: %v %+v", err, vers)
	}

	if err := s.AddCategory(p.ID, "自定义夹"); err != nil {
		t.Fatal(err)
	}
	projRoot, err := s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var catID string
	for _, e := range projRoot {
		if e.IsDir && e.Name == "自定义夹" {
			catID = e.ID
		}
	}
	if err := s.RenameEntry(catID, "新夹"); err != nil {
		t.Fatal(err)
	}
	p2, err := s.ProjectByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if containsString(p2.Categories, "自定义夹") || !containsString(p2.Categories, "新夹") {
		t.Fatalf("根夹改名应改 Categories: %v", p2.Categories)
	}

	put("", "", "说明.txt", []byte("x"), false)
	projRoot, err = s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var rootFile string
	for _, e := range projRoot {
		if e.Name == "说明.txt" {
			rootFile = e.ID
		}
	}
	if rootFile == "" {
		t.Fatal("根目录应有说明.txt")
	}
	if err := s.RenameEntry(rootFile, "新夹"); err != ErrExists {
		t.Fatalf("与文件夹同名应拒绝，得到 %v", err)
	}
	if err := s.RenameEntry(rootFile, RootVersionDir); err != ErrReservedName {
		t.Fatalf("系统名应拒绝，得到 %v", err)
	}
}
