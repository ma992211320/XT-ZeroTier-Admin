package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func catalogNames(items []CatalogItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

func hasCatalogName(items []CatalogItem, name string) bool {
	for _, it := range items {
		if it.Name == name {
			return true
		}
	}
	return false
}

func TestCatalogTracksRenameAndDelete(t *testing.T) {
	s := newTestStore(t)
	if s.CatalogRev() < 1 {
		t.Fatalf("启动后目录版本应为 1，得到 %d", s.CatalogRev())
	}
	sh, p := mustShareProject(t, s)
	if err := s.MkdirCategory(p.ID, "初审", "", "送审资料"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	admin := &Device{Admin: true}
	_, items := s.CatalogFor(admin)
	if !hasCatalogName(items, "送审资料") {
		t.Fatalf("应搜到新建文件夹: %v", catalogNames(items))
	}
	var id string
	for _, it := range items {
		if it.Name == "送审资料" {
			id = it.FileID
		}
	}
	if err := s.RenameEntry(id, "签证"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(admin)
	if hasCatalogName(items, "送审资料") || !hasCatalogName(items, "签证") {
		t.Fatalf("改名后目录应更新: %v", catalogNames(items))
	}
	for _, it := range items {
		if it.Name == "签证" {
			id = it.FileID
		}
	}
	if err := s.DeleteFile(id, "测试", "dev"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(admin)
	if hasCatalogName(items, "签证") {
		t.Fatalf("删除后不应再出现: %v", catalogNames(items))
	}
	_ = sh
}

func TestCatalogIndexesEmptyProjectRoot(t *testing.T) {
	s := newTestStore(t)
	sh, project := mustShareProject(t, s)
	s.SyncCatalog()

	allowed := &Device{Perms: map[string]Perm{sh.ID: {Download: true}}}
	_, items := s.CatalogFor(allowed)
	var roots int
	for _, item := range items {
		if item.ProjectID != project.ID || !item.ProjectRoot {
			continue
		}
		roots++
		if item.Name != project.Name || item.ProjectName != project.Name || item.ShareID != sh.ID ||
			item.Kind != "project" || !item.IsDir || item.FileID != "" || item.Category != "" || item.Rel != "" {
			t.Fatalf("wrong project root: %+v", item)
		}
	}
	if roots != 1 {
		t.Fatalf("fileless project should have one root result, got %d: %v", roots, catalogNames(items))
	}
	_, hidden := s.CatalogFor(&Device{})
	if len(hidden) != 0 {
		t.Fatalf("unavailable share exposed through catalog: %v", catalogNames(hidden))
	}

	oldName := project.Name
	if _, err := s.RenameProject(project.ID, "改名后空项目"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(allowed)
	if hasCatalogName(items, oldName) || !hasCatalogName(items, "改名后空项目") {
		t.Fatalf("project rename did not update its root result: %v", catalogNames(items))
	}
	if err := s.DeleteProject(project.ID, "测试", "dev"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(allowed)
	if len(items) != 0 {
		t.Fatalf("deleted project still has catalog entries: %v", catalogNames(items))
	}
}

func TestCatalogHidesOtherSharesAndDrives(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	other, err := s.CreateShare("B公司", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	op, err := s.CreateProject(other.ID, "别的项目", []string{"初审"}, "测试")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirCategory(p.ID, "初审", "", "自己的"); err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirCategory(op.ID, "初审", "", "别人的项目"); err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirDrive(7, "我的合同"); err != nil {
		t.Fatal(err)
	}
	if err := s.MkdirDrive(8, "别人的网盘"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()

	member := &Device{Perms: map[string]Perm{sh.ID: {Download: true}}}
	_, items := s.CatalogFor(member)
	if !hasCatalogName(items, "自己的") || hasCatalogName(items, "别人的项目") {
		t.Fatalf("应按共享权限过滤: %v", catalogNames(items))
	}
	if hasCatalogName(items, "我的合同") {
		t.Fatal("未验证账号不应看到网盘")
	}

	until := time.Now().Add(time.Hour).Unix()
	me := &Device{AccountID: 7, AccountVerifiedUntil: until, Perms: map[string]Perm{sh.ID: {Download: true}}}
	_, items = s.CatalogFor(me)
	if !hasCatalogName(items, "我的合同") || hasCatalogName(items, "别人的网盘") {
		t.Fatalf("网盘应只含本人: %v", catalogNames(items))
	}
}

func TestCatalogIncludesScanShare(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "扫描文件夹")
	s.SyncCatalog()
	admin := &Device{Admin: true}
	_, items := s.CatalogFor(admin)
	if !hasCatalogName(items, "合同.pdf") {
		t.Fatalf("应搜到扫描文件: %v", catalogNames(items))
	}
	var hit CatalogItem
	for _, it := range items {
		if it.Name == "合同.pdf" {
			hit = it
		}
	}
	if hit.Kind != "scan" || hit.Rel != "扫描文件" || hit.ShareID != sh.ID {
		t.Fatalf("扫描条目不对: %+v", hit)
	}
	outsider := &Device{Perms: map[string]Perm{}}
	_, hidden := s.CatalogFor(outsider)
	if hasCatalogName(hidden, "合同.pdf") {
		t.Fatal("无权限不应看到扫描文件")
	}

	if err := s.RenameScan(sh.ID, "扫描文件", "合同.pdf", "改名.pdf"); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(admin)
	if hasCatalogName(items, "合同.pdf") || !hasCatalogName(items, "改名.pdf") {
		t.Fatalf("改名后应更新: %v", catalogNames(items))
	}
	var id string
	for _, it := range items {
		if it.Name == "改名.pdf" {
			id = it.FileID
		}
	}
	if err := s.RemoveScan(id); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(admin)
	if hasCatalogName(items, "改名.pdf") {
		t.Fatalf("删除后不应再出现: %v", catalogNames(items))
	}

	ext2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(ext2, "新绑定.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RebindScanShare(sh.ID, ext2); err != nil {
		t.Fatal(err)
	}
	s.SyncCatalog()
	_, items = s.CatalogFor(admin)
	if hasCatalogName(items, "已有.txt") || !hasCatalogName(items, "新绑定.txt") {
		t.Fatalf("重新绑定后目录应换成新路径: %v", catalogNames(items))
	}
	_ = ext
}
