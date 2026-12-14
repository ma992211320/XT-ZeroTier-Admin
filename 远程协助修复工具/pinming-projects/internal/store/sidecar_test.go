package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSidecarName(t *testing.T) {
	base, idx, ok := ParseSidecar("测试文件(1).doc")
	if !ok || base != "测试文件.doc" || idx != 1 {
		t.Fatalf("ParseSidecar = %q %d %v", base, idx, ok)
	}
	if SidecarName("测试文件.doc", 2) != "测试文件(2).doc" {
		t.Fatal(SidecarName("测试文件.doc", 2))
	}
	if _, _, ok := ParseSidecar("测试文件 (1).doc"); ok {
		t.Fatal("带空格的 UniqueName 不应当成旁路")
	}
	if _, _, ok := ParseSidecar("测试文件.doc"); ok {
		t.Fatal("原名不应解析成旁路")
	}
}

func TestSidecarRotateHiddenAndVersions(t *testing.T) {
	s := newTestStore(t)
	sh, err := s.CreateShare("B公司", []string{"初审"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(sh.ID, "测试项目", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(s.root, sh.Dir, p.Dir, ActivityLogName)
	if !fileExists(logPath) {
		t.Fatal("新建项目应有操作记录.txt")
	}

	dir := filepath.Join(s.root, sh.Dir, p.Dir, "初审")
	uploadFile(t, s, sh, p, "初审", "报告.doc", []byte("v1"), true)
	uploadFile(t, s, sh, p, "初审", "报告.doc", []byte("v2x"), true)
	uploadFile(t, s, sh, p, "初审", "报告.doc", []byte("v3xx"), true)
	uploadFile(t, s, sh, p, "初审", "报告.doc", []byte("v4xxx"), true)

	cur, _ := os.ReadFile(filepath.Join(dir, "报告.doc"))
	if string(cur) != "v4xxx" {
		t.Fatalf("当前应为第四次: %q", cur)
	}
	s1, _ := os.ReadFile(filepath.Join(dir, "报告(1).doc"))
	s2, _ := os.ReadFile(filepath.Join(dir, "报告(2).doc"))
	s3, _ := os.ReadFile(filepath.Join(dir, "报告(3).doc"))
	if string(s1) != "v3xx" || string(s2) != "v2x" || string(s3) != "v1" {
		t.Fatalf("旁路应为 v3/v2/v1，得到 %q %q %q", s1, s2, s3)
	}

	list, err := s.ListDir(p.ID, "初审", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "报告.doc" {
		t.Fatalf("用户端列表只应有原名: %+v", list)
	}
	if list[0].Versions != 3 {
		t.Fatalf("版本库应保留 3 份，得到 %d", list[0].Versions)
	}

	root, err := s.ListDir(p.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range root {
		if e.Name == ActivityLogName {
			t.Fatal("用户端不应看到操作记录.txt")
		}
	}

	var walked []string
	if err := s.WalkProject(p.ID, []string{"初审"}, func(rel, _ string, _ int64) error {
		walked = append(walked, rel)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(walked) != 1 || walked[0] != "初审/报告.doc" {
		t.Fatalf("打包不应含旁路: %v", walked)
	}

	if _, _, _, err := s.InitUpload("dev1", sh.ID, p.ID, "初审", "报告(1).doc", 4); err == nil {
		t.Fatal("已有原名时不应允许上传旁路名")
	}
	if _, _, _, err := s.InitUploadAt("dev1", sh.ID, p.ID, "", "", ActivityLogName, 4); err != ErrReservedName {
		t.Fatalf("项目根操作记录应拒绝上传: %v", err)
	}

	fileID := EncodeFileID(sh.ID, p.ID, "初审", "报告.doc")
	if err := s.RenameEntry(fileID, "纪要.doc"); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(dir, "纪要.doc")) || !fileExists(filepath.Join(dir, "纪要(1).doc")) {
		t.Fatal("改名后旁路应跟着改名")
	}
	if fileExists(filepath.Join(dir, "报告.doc")) || fileExists(filepath.Join(dir, "报告(1).doc")) {
		t.Fatal("旧旁路名应消失")
	}

	newID := EncodeFileID(sh.ID, p.ID, "初审", "纪要.doc")
	if err := s.DeleteFile(newID, "张三", "d1"); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(dir, "纪要.doc")) || fileExists(filepath.Join(dir, "纪要(1).doc")) {
		t.Fatal("删除当前文件应带走旁路")
	}

	s.AppendProjectActivity(p.ID, FormatActivity("初审", "报告.doc", "sample_owner", "上传"))
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "测试项目") || !strings.Contains(text, "被sample_owner上传") {
		t.Fatalf("操作记录内容不对: %q", text)
	}
	if !bytes.HasPrefix(raw, activityBOM) {
		t.Fatal("操作记录应带 UTF-8 BOM")
	}
}

func TestSidecarMoveOverwrite(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "表.xlsx", []byte("a"), true)
	uploadFile(t, s, sh, p, "初审", "表.xlsx", []byte("ab"), true)
	uploadFile(t, s, sh, p, "终审", "表.xlsx", []byte("old"), true)
	srcID := EncodeFileID(sh.ID, p.ID, "初审", "表.xlsx")
	if err := s.MoveFile(srcID, "终审", true); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(s.root, sh.Dir, p.Dir, "终审")
	got, _ := os.ReadFile(filepath.Join(dst, "表.xlsx"))
	if string(got) != "ab" {
		t.Fatalf("移动后当前应为源文件: %q", got)
	}
	if !fileExists(filepath.Join(dst, "表(1).xlsx")) {
		t.Fatal("覆盖移动后目标旧文件应成旁路")
	}
	list, _ := s.ListDir(p.ID, "终审", "")
	if len(list) != 1 || list[0].Name != "表.xlsx" {
		t.Fatalf("列表应隐藏旁路: %+v", list)
	}
}

func TestSidecarCapRejectsEleventhAndRecovers(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	dir := filepath.Join(s.root, sh.Dir, p.Dir, "初审")
	for i := 1; i <= 10; i++ {
		body := []byte("ver" + itoa(i) + strings.Repeat("x", i))
		uploadFile(t, s, sh, p, "初审", "合同.doc", body, true)
	}
	if !fileExists(filepath.Join(dir, SidecarName("合同.doc", SidecarMaxIndex))) {
		t.Fatal("第 10 次后应有 (9)")
	}
	_, _, _, err := s.InitUpload("dev1", sh.ID, p.ID, "初审", "合同.doc", 8)
	if !errors.Is(err, ErrSidecarLimit) {
		t.Fatalf("第 11 次 Init 应满额，得到 %v", err)
	}
	if !strings.Contains(err.Error(), "初审") || !strings.Contains(err.Error(), "合同.doc") {
		t.Fatalf("文案应带路径: %v", err)
	}
	caps := s.ListSidecarCaps()
	if len(caps) != 1 || caps[0].Name != "合同.doc" || caps[0].Sidecars != 9 {
		t.Fatalf("上限列表: %+v", caps)
	}
	if err := os.Remove(filepath.Join(dir, SidecarName("合同.doc", 9))); err != nil {
		t.Fatal(err)
	}
	uploadFile(t, s, sh, p, "初审", "合同.doc", []byte("after-delete-9xxxx"), true)
	if !fileExists(filepath.Join(dir, SidecarName("合同.doc", 9))) {
		t.Fatal("腾出名额后再传应重新出现 (9)")
	}
	for i := 1; i <= 9; i++ {
		_ = os.Remove(filepath.Join(dir, SidecarName("合同.doc", i)))
	}
	if n := len(s.ListSidecarCaps()); n != 0 {
		t.Fatalf("删旁路后列表应空，得到 %+v", s.ListSidecarCaps())
	}
	uploadFile(t, s, sh, p, "初审", "合同.doc", []byte("again-ok"), true)
}
