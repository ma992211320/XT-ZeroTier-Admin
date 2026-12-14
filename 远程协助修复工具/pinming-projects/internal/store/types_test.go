package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBusinessTypeCreateRenameAndSameName(t *testing.T) {
	s := newTestStore(t)
	sh, err := s.CreateShare("示例公司甲", []string{"初审", "终审"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetShareTypes(sh.ID, DefaultTypes()); err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProjectOwned(sh.ID, "测试", []string{"初审"}, "张三", "dev", "结算审核")
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "结算审核" || p.Dir != "结算审核/测试" {
		t.Fatalf("目录应为 类型/项目名: %+v", p)
	}
	if st, err := os.Stat(filepath.Join(s.root, sh.Dir, "结算审核", "测试", "初审")); err != nil || !st.IsDir() {
		t.Fatal("分类目录没建在业务类型下面")
	}
	other, err := s.CreateProjectOwned(sh.ID, "测试", []string{"初审"}, "张三", "dev", "预算编制")
	if err != nil {
		t.Fatal("不同类型应允许同名项目")
	}
	if other.ID == p.ID {
		t.Fatal("应是另一个项目")
	}
	if _, err := s.CreateProjectOwned(sh.ID, "测试", []string{"初审"}, "张三", "dev", "结算审核"); err != ErrExists {
		t.Fatalf("同类型同名应拒绝: %v", err)
	}
	if _, err := s.CreateProjectOwned(sh.ID, "没类型", []string{"初审"}, "张三", "dev", "不存在"); err == nil {
		t.Fatal("模板外的类型应拒绝")
	}

	marker := filepath.Join(s.root, sh.Dir, "结算审核", "测试", "初审", "a.txt")
	if err := os.WriteFile(marker, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	ver := s.projectVerAbs(sh.Dir, p.Dir, "初审")
	if err := os.MkdirAll(ver, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ver, "old.bin"), []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := s.RenameProject(p.ID, "测试改名")
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != "结算审核/测试改名" || got.Type != "结算审核" {
		t.Fatalf("改名后类型应保留: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, "结算审核", "测试改名", "初审", "a.txt")); err != nil {
		t.Fatal("项目目录没跟着改名")
	}
	if _, err := os.Stat(s.projectVerAbs(sh.Dir, got.Dir, "初审", "old.bin")); err != nil {
		t.Fatal("版本库没跟着改名")
	}

	moved, err := s.SetProjectType(got.ID, "预算审核", "张三")
	if err != nil {
		t.Fatal(err)
	}
	if moved.Type != "预算审核" || moved.Dir != "预算审核/测试改名" {
		t.Fatalf("改类型后目录不对: %+v", moved)
	}
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, "预算审核", "测试改名", "初审", "a.txt")); err != nil {
		t.Fatal("改类型后文件不在新目录")
	}
	if _, err := os.Stat(s.projectVerAbs(sh.Dir, moved.Dir, "初审", "old.bin")); err != nil {
		t.Fatal("改类型后版本库不在新目录")
	}
	logb, err := os.ReadFile(s.projectAbs(sh, moved, ActivityLogName))
	if err != nil || !strings.Contains(string(logb), "预算审核") {
		t.Fatalf("操作记录未记下改类型: %s %v", logb, err)
	}
}

func TestSetProjectTypesAndRenameShareType(t *testing.T) {
	s := newTestStore(t)
	sh, err := s.CreateShare("示例公司甲", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetShareTypes(sh.ID, []string{"结算审核", "预算编制"}); err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateProject(sh.ID, "旧项目A", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateProject(sh.ID, "旧项目B", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if a.Type != "" || a.Dir != "旧项目A" {
		t.Fatalf("不带类型应落在共享根下: %+v", a)
	}
	res := s.SetProjectTypes([]string{a.ID, b.ID, "missing"}, "结算审核", "管理员")
	if len(res) != 3 || !res[0].OK || !res[1].OK || res[2].OK {
		t.Fatalf("批量结果不对: %+v", res)
	}
	got, _ := s.ProjectByID(a.ID)
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, "结算审核", "旧项目A")); err != nil || got.Type != "结算审核" {
		t.Fatalf("批量归类失败: %+v %v", got, err)
	}

	if _, err := s.RenameShareType(sh.ID, "结算审核", "结算复审"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.ProjectByID(a.ID)
	sh, _ = s.ShareByID(sh.ID)
	if got.Type != "结算复审" || got.Dir != "结算复审/旧项目A" {
		t.Fatalf("类型改名后项目没跟上: %+v", got)
	}
	if !containsString(sh.Types, "结算复审") || containsString(sh.Types, "结算审核") {
		t.Fatalf("模板没改名: %v", sh.Types)
	}
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, "结算复审", "旧项目A")); err != nil {
		t.Fatal("类型目录没改名")
	}
	if _, err := s.SetShareTypes(sh.ID, []string{"预算编制"}); err == nil {
		t.Fatal("还有项目的类型不能删")
	}
}

func TestMoveAndRecycleKeepType(t *testing.T) {
	s := newTestStore(t)
	from, err := s.CreateShare("甲公司", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := s.CreateShare("乙公司", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetShareTypes(from.ID, []string{"结算审核", "预算编制"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetShareTypes(dest.ID, []string{"预算编制"}); err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProjectOwned(from.ID, "测试", []string{"初审"}, "t", "", "结算审核")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.projectAbs(from, p), "初审", "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveProject(p.ID, dest.ID, "张三"); err == nil {
		t.Fatal("目标没有原类型时应拒绝")
	}
	got, err := s.MoveProjectTo(p.ID, dest.ID, "预算编制", "张三")
	if err != nil {
		t.Fatal(err)
	}
	dest, _ = s.ShareByID(dest.ID)
	if got.Type != "预算编制" || got.ShareID != dest.ID {
		t.Fatalf("没落到指定类型: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.root, dest.Dir, "预算编制", "测试", "初审", "a.txt")); err != nil {
		t.Fatal("文件没到目标类型目录")
	}

	if err := s.DeleteProject(got.ID, "张三", "dev"); err != nil {
		t.Fatal(err)
	}
	items := s.ListRecycle()
	if len(items) != 1 || items[0].Where != "乙公司/预算编制/测试" {
		t.Fatalf("回收站原位置应带类型: %+v", items)
	}
	if _, err := s.SetShareTypes(dest.ID, []string{}); err != nil {
		t.Fatalf("项目已删除，应允许去掉业务类型: %v", err)
	}
	// 类型已从模板移除：还原为未分类。
	if err := s.RestoreRecycle(items[0].ID); err != nil {
		t.Fatal(err)
	}
	ps := s.ListProjects(dest.ID)
	if len(ps) != 1 || ps[0].Type != "" {
		t.Fatalf("类型被删后应还原为未分类: %+v", ps)
	}
	if _, err := os.Stat(filepath.Join(s.root, dest.Dir, ps[0].Name, "初审", "a.txt")); err != nil {
		t.Fatal("未分类项目应直接在共享下")
	}
}
