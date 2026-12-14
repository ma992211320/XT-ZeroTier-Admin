package store

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// mustShareProject 建一个共享 + 项目，返回两者。
func mustShareProject(t *testing.T, s *Store) (*Share, *Project) {
	t.Helper()
	sh, err := s.CreateShare("A公司", nil, 3)
	if err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
	p, err := s.CreateProject(sh.ID, "示例工程三期", []string{"初审", "终审"}, "测试")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	return sh, p
}

func TestOpenCreatesLayout(t *testing.T) {
	s := newTestStore(t)
	for _, d := range []string{VersionsDir, QuarantDir, RecycleDir, AuditDir, DriveDir} {
		if st, err := os.Stat(s.SysPath(d)); err != nil || !st.IsDir() {
			t.Errorf("系统目录 %s 没建出来", d)
		}
	}
	if _, err := os.Stat(s.SysPath(DBFile)); err != nil {
		t.Error("meta.db 没落盘")
	}
	if _, err := os.Stat(s.SysPath(ConfigFile)); !os.IsNotExist(err) {
		t.Error("新库不应留下 config.json")
	}
}

func TestCreateShareAndProject(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)

	if len(sh.Categories) != len(defaultCategories) {
		t.Errorf("未指定分类时应回落默认全集，得到 %v", sh.Categories)
	}
	if len(p.Categories) != 2 {
		t.Errorf("项目应只有勾选的 2 个分类，得到 %v", p.Categories)
	}
	// 勾选的分类目录都要建出来
	for _, c := range p.Categories {
		if st, err := os.Stat(filepath.Join(s.root, sh.Dir, p.Dir, c)); err != nil || !st.IsDir() {
			t.Errorf("分类目录 %s 没建出来", c)
		}
	}
	// 没勾的不该建
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, p.Dir, "合同存档")); err == nil {
		t.Error("没勾选的分类不该建目录")
	}

	// 重名共享 / 重名项目
	if _, err := s.CreateShare("A公司", nil, 3); err != ErrExists {
		t.Errorf("重名共享应返回 ErrExists，得到 %v", err)
	}
	if _, err := s.CreateProject(sh.ID, "示例工程三期", nil, "x"); err != ErrExists {
		t.Errorf("重名项目应返回 ErrExists，得到 %v", err)
	}
	// 模板外的分类必须拒绝
	if _, err := s.CreateProject(sh.ID, "别的项目", []string{"不存在的分类"}, "x"); err == nil {
		t.Error("模板外的分类必须拒绝")
	}
	owned, err := s.CreateProjectOwned(sh.ID, "记下创建人", []string{"初审"}, "张三（电脑）", "dev-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if owned.CreatedByID != "dev-1" || owned.CreatedBy != "张三（电脑）" {
		t.Fatalf("CreateProjectOwned 应记下创建人: %+v", owned)
	}
}

func TestCreateShareRejectsSystemDir(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.CreateShare(SysDir, nil, 3); err == nil {
		t.Fatal("必须禁止把共享建成 _系统，否则会污染系统目录")
	}
	if _, err := s.CreateShare("../逃逸", nil, 3); err == nil {
		t.Fatal("必须禁止路径穿越的共享名")
	}
}

func TestReloadPersistsEverything(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sh, p := mustShareProject(t, s)

	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("重新打开失败: %v", err)
	}
	if len(s2.ListShares()) != 1 || len(s2.ListProjects(sh.ID)) != 1 {
		t.Fatal("重启后共享/项目丢失")
	}
	if got, err := s2.ProjectByID(p.ID); err != nil || got.Name != "示例工程三期" {
		t.Errorf("重启后项目读取异常: %v %v", got, err)
	}
}

// ---------------------------------------------------------------------------
// 上传
// ---------------------------------------------------------------------------

// uploadFile 走完整的分块上传流程，返回落库文件名。
func uploadFile(t *testing.T, s *Store, sh *Share, p *Project, cat, name string, data []byte, overwrite bool) string {
	t.Helper()
	id, chunks, received, err := s.InitUpload("dev1", sh.ID, p.ID, cat, name, int64(len(data)))
	if err != nil {
		t.Fatalf("InitUpload: %v", err)
	}
	if len(received) != 0 {
		t.Fatalf("新会话不该有已收块，得到 %v", received)
	}
	for i := 0; i < chunks; i++ {
		lo := i * ChunkSize
		hi := lo + ChunkSize
		if hi > len(data) {
			hi = len(data)
		}
		if err := s.WriteChunk(id, i, bytes.NewReader(data[lo:hi])); err != nil {
			t.Fatalf("WriteChunk %d: %v", i, err)
		}
	}
	final, _, err := s.CommitUpload(id, sh.KeepVer, overwrite)
	if err != nil {
		t.Fatalf("CommitUpload: %v", err)
	}
	return final
}

func TestUploadRoundTrip(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)

	data := bytes.Repeat([]byte("品茗"), 1000)
	name := uploadFile(t, s, sh, p, "初审", "图纸.dwg", data, true)
	if name != "图纸.dwg" {
		t.Errorf("落库文件名 = %q", name)
	}

	got, err := os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "图纸.dwg"))
	if err != nil {
		t.Fatalf("落库文件读不到: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Error("落库内容与上传内容不一致")
	}

	files, err := s.ListFiles(p.ID, "初审")
	if err != nil || len(files) != 1 {
		t.Fatalf("ListFiles = %v, err=%v", files, err)
	}
	if files[0].Size != int64(len(data)) {
		t.Errorf("列表里的大小不对: %d", files[0].Size)
	}
	// 会话目录必须清干净，不能在隔离区留垃圾
	entries, _ := os.ReadDir(s.SysPath(QuarantDir))
	if len(entries) != 0 {
		t.Errorf("上传完成后隔离区应清空，残留 %d 项", len(entries))
	}
}

func TestUploadMultiChunkAndResume(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)

	// 造一个 2.5 块的文件
	size := ChunkSize*2 + 1234
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i % 251)
	}

	id, chunks, _, err := s.InitUpload("dev1", sh.ID, p.ID, "初审", "大文件.bin", int64(size))
	if err != nil {
		t.Fatal(err)
	}
	if chunks != 3 {
		t.Fatalf("块数应为 3，得到 %d", chunks)
	}

	// 只传前两块，模拟中途断线
	for i := 0; i < 2; i++ {
		lo, hi := i*ChunkSize, (i+1)*ChunkSize
		if err := s.WriteChunk(id, i, bytes.NewReader(data[lo:hi])); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.AssembleUpload(id); err == nil {
		t.Error("缺块时 AssembleUpload 必须报错，不能拼出截断文件")
	}

	// 重新 init：应命中同一会话并告知已收两块
	id2, _, received, err := s.InitUpload("dev1", sh.ID, p.ID, "初审", "大文件.bin", int64(size))
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id {
		t.Errorf("同一文件重新 init 应命中同一会话: %s vs %s", id, id2)
	}
	if len(received) != 2 {
		t.Fatalf("应报告已收 2 块，得到 %v", received)
	}

	// 补最后一块
	if err := s.WriteChunk(id, 2, bytes.NewReader(data[2*ChunkSize:])); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CommitUpload(id, sh.KeepVer, true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "大文件.bin"))
	if !bytes.Equal(got, data) {
		t.Error("多块合并后内容不一致")
	}
}

func TestWriteChunkRejectsBadSizeAndIndex(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	data := make([]byte, ChunkSize+10)
	id, _, _, err := s.InitUpload("dev1", sh.ID, p.ID, "初审", "x.bin", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(id, 5, bytes.NewReader(nil)); err != ErrChunkRange {
		t.Errorf("越界块序号应返回 ErrChunkRange，得到 %v", err)
	}
	// 第 0 块必须是整块，短了要拒
	if err := s.WriteChunk(id, 0, bytes.NewReader([]byte("太短"))); err == nil {
		t.Error("非末块大小不足时必须拒收")
	}
	// 末块超长也要拒
	if err := s.WriteChunk(id, 1, bytes.NewReader(make([]byte, 999))); err == nil {
		t.Error("末块超长时必须拒收")
	}
}

func TestUploadNoOverwriteRenames(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "报告.docx", []byte("v1"), true)
	// 大小不同才会是另一个会话，这里内容长度不同即可
	name := uploadFile(t, s, sh, p, "初审", "报告.docx", []byte("version2"), false)
	if name != "报告 (2).docx" {
		t.Errorf("不覆盖时应另存为「报告 (2).docx」，得到 %q", name)
	}
}

// ---------------------------------------------------------------------------
// 版本
// ---------------------------------------------------------------------------

func TestVersioningKeepsN(t *testing.T) {
	s := newTestStore(t)
	sh, err := s.CreateShare("B公司", []string{"初审"}, 3) // 保留 3 个版本
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(sh.ID, "项目X", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}

	// 覆盖 6 次，每次内容长度不同（避免命中同一续传会话）
	for i := 1; i <= 6; i++ {
		uploadFile(t, s, sh, p, "初审", "报告.txt", []byte(strings.Repeat("x", i)), true)
	}

	fileID := EncodeFileID(sh.ID, p.ID, "初审", "报告.txt")
	vers, err := s.ListVersions(fileID)
	if err != nil {
		t.Fatal(err)
	}
	if len(vers) != 3 {
		t.Fatalf("保留数为 3 时应只剩 3 个版本，得到 %d 个", len(vers))
	}
	// 当前文件应是最后一次上传的内容
	cur, _ := os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "报告.txt"))
	if string(cur) != strings.Repeat("x", 6) {
		t.Errorf("当前文件内容不对: %q", cur)
	}
	// 列表里的版本计数要对上
	files, _ := s.ListFiles(p.ID, "初审")
	if len(files) != 1 || files[0].Versions != 3 {
		t.Errorf("ListFiles 里的版本数不对: %+v", files)
	}
}

func TestRestoreVersion(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "合同.txt", []byte("第一版"), true)
	uploadFile(t, s, sh, p, "初审", "合同.txt", []byte("第二版内容"), true)

	fileID := EncodeFileID(sh.ID, p.ID, "初审", "合同.txt")
	vers, err := s.ListVersions(fileID)
	if err != nil || len(vers) != 1 {
		t.Fatalf("应有 1 个历史版本: %v %v", vers, err)
	}
	if err := s.RestoreVersion(vers[0].ID, sh.KeepVer); err != nil {
		t.Fatalf("RestoreVersion: %v", err)
	}
	cur, _ := os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "合同.txt"))
	if string(cur) != "第一版" {
		t.Errorf("还原后内容应为第一版，得到 %q", cur)
	}
	// 还原本身也要留痕：第二版应进了版本库
	vers2, _ := s.ListVersions(fileID)
	if len(vers2) != 2 {
		t.Errorf("还原操作应把当前版本也存进版本库，现有 %d 个", len(vers2))
	}
}

// ---------------------------------------------------------------------------
// 回收站
// ---------------------------------------------------------------------------

func TestMoveFileBetweenCategories(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "报告.doc", []byte("v1"), true)
	srcID := EncodeFileID(sh.ID, p.ID, "初审", "报告.doc")
	if err := s.MoveFile(srcID, "终审", false); err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	if fileExists(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "报告.doc")) {
		t.Fatal("源分类不应还留着文件")
	}
	got, err := os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "终审", "报告.doc"))
	if err != nil || string(got) != "v1" {
		t.Fatalf("目标分类文件不对: %s %v", got, err)
	}

	uploadFile(t, s, sh, p, "初审", "报告.doc", []byte("new"), true)
	srcID = EncodeFileID(sh.ID, p.ID, "初审", "报告.doc")
	if err := s.MoveFile(srcID, "终审", false); err != ErrExists {
		t.Fatalf("同名不覆盖应失败: %v", err)
	}
	if err := s.MoveFile(srcID, "终审", true); err != nil {
		t.Fatalf("覆盖移动: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "终审", "报告.doc"))
	if err != nil || string(got) != "new" {
		t.Fatalf("覆盖后内容不对: %s %v", got, err)
	}
	dstID := EncodeFileID(sh.ID, p.ID, "终审", "报告.doc")
	vers, err := s.ListVersions(dstID)
	if err != nil || len(vers) == 0 {
		t.Fatalf("覆盖后应有历史版本: %+v %v", vers, err)
	}
}

func TestDeleteAndRestoreFile(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "待删.txt", []byte("内容"), true)

	fileID := EncodeFileID(sh.ID, p.ID, "初审", "待删.txt")
	if err := s.DeleteFile(fileID, "张三", "d1"); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	if fileExists(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "待删.txt")) {
		t.Error("删除后原位置不该还有文件")
	}
	items := s.ListRecycle()
	if len(items) != 1 || items[0].Name != "待删.txt" || items[0].DeletedBy != "张三" {
		t.Fatalf("回收站内容不对: %+v", items)
	}
	if items[0].Where != "A公司/示例工程三期/初审" {
		t.Errorf("原位置记录不对: %q", items[0].Where)
	}
	if items[0].DeletedDev != "d1" || !RecycleOwnedBy("d1", "张三", items[0]) {
		t.Errorf("应记下删除者设备: %+v", items[0])
	}
	if RecycleOwnedBy("d2", "李四", items[0]) {
		t.Error("别人不应算所有者")
	}

	if err := s.RestoreRecycle(items[0].ID); err != nil {
		t.Fatalf("RestoreRecycle: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(s.root, sh.Dir, p.Dir, "初审", "待删.txt"))
	if err != nil || string(got) != "内容" {
		t.Errorf("还原后文件不对: %q %v", got, err)
	}
	if len(s.ListRecycle()) != 0 {
		t.Error("还原后回收站应清空该条目")
	}
}

func TestDeleteProjectGoesToRecycle(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "a.txt", []byte("x"), true)

	if err := s.DeleteProject(p.ID, "管理员", "adm"); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if len(s.ListProjects(sh.ID)) != 0 {
		t.Error("项目应已从列表移除")
	}
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, p.Dir)); err == nil {
		t.Error("项目目录应已搬走")
	}
	items := s.ListRecycle()
	if len(items) != 1 || !items[0].IsDir {
		t.Fatalf("回收站应有一条目录条目: %+v", items)
	}
	// 共享下还有项目时不能删共享；项目删完后可以
	if err := s.DeleteShare(sh.ID); err != nil {
		t.Errorf("项目清空后应允许删共享: %v", err)
	}
}

func TestRestoreDeletedProject(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	uploadFile(t, s, sh, p, "初审", "a.txt", []byte("x"), true)
	if err := s.DeleteProject(p.ID, "管理员", "adm"); err != nil {
		t.Fatal(err)
	}
	items := s.ListRecycle()
	if len(items) != 1 || !items[0].IsDir {
		t.Fatalf("回收站应有项目: %+v", items)
	}
	if err := s.RestoreRecycle(items[0].ID); err != nil {
		t.Fatalf("RestoreRecycle 项目: %v", err)
	}
	ps := s.ListProjects(sh.ID)
	if len(ps) != 1 {
		t.Fatalf("还原后应有项目: %+v", ps)
	}
	got, err := os.ReadFile(filepath.Join(s.root, sh.Dir, ps[0].Dir, "初审", "a.txt"))
	if err != nil || string(got) != "x" {
		t.Fatalf("还原后文件不对: %s %v", got, err)
	}
	if len(s.ListRecycle()) != 0 {
		t.Error("还原后回收站应空")
	}
}

func TestDeleteShareBlockedWhenNotEmpty(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustShareProject(t, s)
	if err := s.DeleteShare(sh.ID); err == nil {
		t.Error("共享下有项目时必须拒绝删除")
	}
}

// ---------------------------------------------------------------------------
// 设备与权限
// ---------------------------------------------------------------------------

func TestDeviceRegisterApproveAuth(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustShareProject(t, s)

	secret := NewSecret()
	d, err := s.Register("fp-001", "LAPTOP-A", "guo", "192.168.42.10", secret)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if d.Status != "pending" {
		t.Errorf("新设备应为 pending，得到 %s", d.Status)
	}
	// 未批准前令牌不可用
	if _, err := s.AuthByToken(secret); err != ErrDevicePending {
		t.Errorf("未批准设备应返回 ErrDevicePending，得到 %v", err)
	}

	if err := s.SetDeviceStatus("fp-001", "approved", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPerms("fp-001", map[string]Perm{sh.ID: {Download: true}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AuthByToken(secret)
	if err != nil {
		t.Fatalf("批准后应能认证: %v", err)
	}
	if !got.Can(sh.ID).Download || got.Can(sh.ID).Upload {
		t.Errorf("权限不对: %+v", got.Can(sh.ID))
	}
	// 错令牌
	if _, err := s.AuthByToken(NewSecret()); err != ErrBadToken {
		t.Errorf("随机令牌应返回 ErrBadToken，得到 %v", err)
	}
	// 吊销立即生效
	if err := s.SetDeviceStatus("fp-001", "revoked", "离职"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AuthByToken(secret); err != ErrDeviceRevoked {
		t.Errorf("吊销后应返回 ErrDeviceRevoked，得到 %v", err)
	}
}

func TestApprovedDeviceSlotCannotBeHijacked(t *testing.T) {
	s := newTestStore(t)
	secret := NewSecret()
	if _, err := s.Register("fp-002", "PC", "u", "10.0.0.1", secret); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceStatus("fp-002", "approved", ""); err != nil {
		t.Fatal(err)
	}
	// 另一台机器冒用同一个指纹 + 自己的密钥
	if _, err := s.Register("fp-002", "PC", "u", "10.0.0.9", NewSecret()); err != ErrDeviceTaken {
		t.Errorf("已批准的设备槽位不该被顶替，得到 %v", err)
	}
	// 原密钥仍然有效
	if _, err := s.AuthByToken(secret); err != nil {
		t.Errorf("原设备令牌应仍然有效: %v", err)
	}
}

func TestDeviceLabelPrefersAccountName(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Register("fp-name", "DESKTOP-A", "u", "192.168.42.10", NewSecret()); err != nil {
		t.Fatal(err)
	}
	d, err := s.DeviceByID("fp-name")
	if err != nil {
		t.Fatal(err)
	}
	if d.Label() != "DESKTOP-A" {
		t.Fatalf("无名称时应回落机器名，得到 %s", d.Label())
	}
	if n := s.SetDisplayNames(map[string]string{"192.168.42.10": "网络备注名"}); n != 1 {
		t.Fatalf("应写入 1 条网络备注，得到 %d", n)
	}
	if d.Label() != "网络备注名（DESKTOP-A）" {
		t.Fatalf("有网络备注时应带机器名，得到 %s", d.Label())
	}
	if err := s.SetDeviceAccountName("fp-name", "示例成员丁"); err != nil {
		t.Fatal(err)
	}
	if d.ShownName() != "示例成员丁" || d.Label() != "示例成员丁（DESKTOP-A）" {
		t.Fatalf("账号姓名应优先于网络备注，得到 %s / %s", d.ShownName(), d.Label())
	}
	if err := s.SetDeviceAccountName("fp-name", ""); err == nil {
		t.Fatal("空姓名应拒绝")
	}
}

func TestListDevicesHidesTokenHash(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Register("fp-003", "PC", "u", "10.0.0.1", NewSecret()); err != nil {
		t.Fatal(err)
	}
	for _, d := range s.ListDevices() {
		if d.TokenHash != "" {
			t.Error("对外列表绝不能带令牌哈希")
		}
	}
}

func TestAdminBypassesPerms(t *testing.T) {
	d := &Device{Admin: true, Perms: map[string]Perm{}}
	if p := d.Can("任意共享"); !p.Download || !p.Upload || !p.Delete {
		t.Error("管理员应对所有共享有全权限")
	}
}

func TestMigrateV1UploadBecomesDelete(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, SysDir), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{
	  "version": 1,
	  "settings": {},
	  "shares": [{"id":"s1","name":"A公司","dir":"A公司","categories":["初审"],"keepVer":3,"createdAt":"2026-01-01 00:00:00"}],
	  "projects": [],
	  "devices": {
	    "fp-1": {
	      "id":"fp-1","machine":"PC","user":"u","status":"approved",
	      "perms":{"s1":{"download":true,"upload":true}},
	      "createdAt":"2026-01-01 00:00:00"
	    }
	  }
	}`
	if err := os.WriteFile(filepath.Join(dir, SysDir, ConfigFile), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.DeviceByID("fp-1")
	if err != nil {
		t.Fatal(err)
	}
	p := d.Can("s1")
	if !p.Delete || !p.Upload {
		t.Fatalf("升级后有上传应补上删除: %+v", p)
	}
	if err := s.SetPerms("fp-1", map[string]Perm{"s1": {Download: true, Upload: true, Delete: false}}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := s2.DeviceByID("fp-1")
	if err != nil {
		t.Fatal(err)
	}
	if d2.Can("s1").Delete {
		t.Fatal("已是 v2 后不应再次把删除权补回去")
	}
}

func TestSetShareNoCreateLeavesCategories(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustShareProject(t, s)
	cats := append([]string(nil), sh.Categories...)
	got, err := s.SetShareNoCreate(sh.ID, true)
	if err != nil || !got.NoCreate {
		t.Fatalf("禁止新建: %+v %v", got, err)
	}
	if strings.Join(got.Categories, ",") != strings.Join(cats, ",") {
		t.Fatal("不应改分类")
	}
	if _, err := s.UpdateShare(sh.ID, cats, sh.KeepVer); err != nil {
		t.Fatal(err)
	}
	sh2, err := s.ShareByID(sh.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !sh2.NoCreate {
		t.Fatal("改分类不应清掉禁止新建")
	}
}

func TestNewShareAllowsCreate(t *testing.T) {
	s := newTestStore(t)
	sh, err := s.CreateShare("扫描资料", []string{"合同存档"}, 3)
	if err != nil || sh.NoCreate {
		t.Fatalf("新建共享默认应允许建项目: %+v %v", sh, err)
	}
}

// ---------------------------------------------------------------------------
// 审计
// ---------------------------------------------------------------------------

func TestAuditAppendAndRead(t *testing.T) {
	s := newTestStore(t)
	for i := 0; i < 3; i++ {
		s.Audit(AuditEntry{Device: "d1", Who: "张三", Action: "upload",
			Target: fmt.Sprintf("A公司/项目/初审/f%d.txt", i), Bytes: int64(i)})
	}
	got := s.ReadAudit("", 10)
	if len(got) != 3 {
		t.Fatalf("应读到 3 条审计，得到 %d", len(got))
	}
	// 倒序：最后写的在最前
	if !strings.HasSuffix(got[0].Target, "f2.txt") {
		t.Errorf("审计应按时间倒序，首条为 %q", got[0].Target)
	}
	if got[0].Result != "ok" {
		t.Errorf("Result 缺省应为 ok，得到 %q", got[0].Result)
	}
	if len(s.AuditMonths()) != 1 {
		t.Errorf("应有 1 个月份的日志: %v", s.AuditMonths())
	}
	month, raw, err := s.ReadAuditFile("")
	if err != nil {
		t.Fatalf("ReadAuditFile: %v", err)
	}
	if month != time.Now().Format("2006-01") {
		t.Errorf("空月份应回落当月，得到 %s", month)
	}
	if !strings.Contains(string(raw), "f2.txt") {
		t.Errorf("导出文件应含原始记录，得到 %s", raw)
	}
	if _, _, err := s.ReadAuditFile("not-a-month"); err == nil {
		t.Error("非法月份必须拒绝")
	}
	if _, _, err := s.ReadAuditFile("1999-01"); err == nil {
		t.Error("不存在的月份应提示没有文件")
	}
	if n := s.CountAuditLines(""); n != 3 {
		t.Errorf("当月应有 3 行审计，得到 %d", n)
	}

	dir := s.SysPath(AuditDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	s.Audit(AuditEntry{Who: "张三", Action: "download", Target: "A公司/项目/初审/f0.txt"})
	got = s.ReadAudit("", 10)
	if len(got) != 1 || got[0].Action != "download" {
		t.Fatalf("目录被删后仍应能写入并读到审计: %+v", got)
	}
}

func TestAuditFileStateAndLastError(t *testing.T) {
	s := newTestStore(t)
	if s.AuditFileState("") != AuditStateMissing {
		t.Fatalf("尚无文件应为 missing，得到 %s", s.AuditFileState(""))
	}
	if s.LastAuditError() != "" {
		t.Fatalf("未写入前不应有错误: %s", s.LastAuditError())
	}
	s.Audit(AuditEntry{Who: "张三", Action: "upload", Target: "A公司/项目/初审/a.txt"})
	if s.LastAuditError() != "" {
		t.Fatalf("写入成功应清空错误: %s", s.LastAuditError())
	}
	if s.AuditFileState("") != AuditStateOK {
		t.Fatalf("有内容应为 ok，得到 %s", s.AuditFileState(""))
	}
	if err := s.ProbeAudit(); err != nil {
		t.Fatalf("ProbeAudit: %v", err)
	}

	path := s.SysPath(AuditDir, "audit-"+time.Now().Format("2006-01")+".log")
	if err := os.WriteFile(path, []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.AuditFileState("") != AuditStateEmpty {
		t.Fatalf("空白文件应为 empty，得到 %s", s.AuditFileState(""))
	}

	called := 0
	old := RepairAuditDir
	RepairAuditDir = func(dir string) error {
		called++
		return nil
	}
	t.Cleanup(func() { RepairAuditDir = old })

	dir := s.SysPath(AuditDir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Audit(AuditEntry{Who: "张三", Action: "download", Target: "x"})
	if s.LastAuditError() == "" {
		t.Fatal("目录被文件占住时应记下错误")
	}
	if called != 1 {
		t.Fatalf("写失败应尝试修 ACL，调用 %d 次", called)
	}
	if s.AuditFileState("") != AuditStateDenied {
		t.Fatalf("路径不是文件时应为 denied，得到 %s", s.AuditFileState(""))
	}
}

// ---------------------------------------------------------------------------
// 越权访问
// ---------------------------------------------------------------------------

func TestResolveFileRejectsCrossProject(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	sh2, err := s.CreateShare("B公司", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	// 把 B 公司的共享 ID 和 A 公司的项目 ID 拼在一起，必须被识破
	evil := EncodeFileID(sh2.ID, p.ID, "初审", "x.txt")
	if _, err := s.ResolveFile(evil); err == nil {
		t.Error("跨共享拼接的句柄必须被拒绝")
	}
	// 项目里没有的分类
	evil2 := EncodeFileID(sh.ID, p.ID, "合同存档", "x.txt")
	if _, err := s.ResolveFile(evil2); err == nil {
		t.Error("项目未启用的分类必须被拒绝")
	}
	// 文件名里带穿越
	evil3 := EncodeFileID(sh.ID, p.ID, "初审", "../../../_系统/config.json")
	if _, err := s.ResolveFile(evil3); err == nil {
		t.Error("文件名含路径穿越必须被拒绝")
	}
}

func TestRenameShareAndProjectMovesDir(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	marker := filepath.Join(s.root, sh.Dir, p.Dir, "初审", "a.txt")
	if err := os.WriteFile(marker, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 造一份版本库目录，改名后应跟着走
	ver := s.SysPath(VersionsDir, sh.Dir, p.Dir, "初审")
	if err := os.MkdirAll(ver, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ver, "old.bin"), []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RenameProject(p.ID, "示例工程四期"); err != nil {
		t.Fatalf("RenameProject: %v", err)
	}
	got, err := s.ProjectByID(p.ID)
	if err != nil || got.Name != "示例工程四期" || got.Dir != "示例工程四期" {
		t.Fatalf("项目元数据没改: %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, "示例工程四期", "初审", "a.txt")); err != nil {
		t.Fatal("项目目录没搬过去")
	}
	if _, err := os.Stat(s.SysPath(VersionsDir, sh.Dir, "示例工程四期", "初审", "old.bin")); err != nil {
		t.Fatal("项目版本库没搬过去")
	}

	if _, err := s.RenameShare(sh.ID, "B集团"); err != nil {
		t.Fatalf("RenameShare: %v", err)
	}
	gotSh, err := s.ShareByID(sh.ID)
	if err != nil || gotSh.Name != "B集团" || gotSh.Dir != "B集团" {
		t.Fatalf("共享元数据没改: %+v %v", gotSh, err)
	}
	if _, err := os.Stat(filepath.Join(s.root, "B集团", "示例工程四期", "初审", "a.txt")); err != nil {
		t.Fatal("共享目录没搬过去")
	}
	if _, err := os.Stat(s.SysPath(VersionsDir, "B集团", "示例工程四期", "初审", "old.bin")); err != nil {
		t.Fatal("共享版本库没搬过去")
	}
}

func TestMoveProjectToOtherShare(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	dest, err := s.CreateShare("B公司", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(s.root, sh.Dir, p.Dir, "初审", "a.txt")
	if err := os.WriteFile(marker, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	ver := s.SysPath(VersionsDir, sh.Dir, p.Dir, "初审")
	if err := os.MkdirAll(ver, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ver, "old.bin"), []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := s.MoveProject(p.ID, dest.ID, "张三")
	if err != nil {
		t.Fatal(err)
	}
	if got.ShareID != dest.ID {
		t.Fatalf("归属应改到目标共享: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.root, sh.Dir, p.Dir)); !os.IsNotExist(err) {
		t.Fatal("原共享下的项目目录应已搬走")
	}
	if _, err := os.Stat(filepath.Join(s.root, dest.Dir, p.Dir, "初审", "a.txt")); err != nil {
		t.Fatal("项目目录没到目标共享")
	}
	if _, err := os.Stat(s.SysPath(VersionsDir, dest.Dir, p.Dir, "初审", "old.bin")); err != nil {
		t.Fatal("版本库没到目标共享")
	}
	logb, err := os.ReadFile(filepath.Join(s.root, dest.Dir, p.Dir, ActivityLogName))
	if err != nil || !strings.Contains(string(logb), "从「A公司」移动到「B公司」") {
		t.Fatalf("操作记录未记下移动: %s %v", logb, err)
	}

	dup, err := s.CreateProject(sh.ID, "另一个", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.root, dest.Dir, dup.Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveProject(dup.ID, dest.ID, "张三"); err == nil {
		t.Fatal("目标已有同名目录应拒绝")
	}

	busy, err := s.CreateProject(sh.ID, "正在传", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InitUpload("dev", sh.ID, busy.ID, "初审", "a.txt", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveProject(busy.ID, dest.ID, "张三"); err == nil {
		t.Fatal("上传中应拒绝移动")
	}
}

func TestRenameRejectsDuplicateAndActiveUpload(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	if _, err := s.CreateShare("B公司", nil, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenameShare(sh.ID, "B公司"); err != ErrExists {
		t.Errorf("重名共享应返回 ErrExists，得到 %v", err)
	}
	if _, err := s.CreateProject(sh.ID, "另一个", []string{"初审"}, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenameProject(p.ID, "另一个"); err != ErrExists {
		t.Errorf("重名项目应返回 ErrExists，得到 %v", err)
	}

	if _, _, _, err := s.InitUpload("dev1", sh.ID, p.ID, "初审", "x.bin", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenameShare(sh.ID, "新共享"); err != ErrUploading {
		t.Errorf("有上传时应拒绝改共享名，得到 %v", err)
	}
	if _, err := s.RenameProject(p.ID, "新项目"); err != ErrUploading {
		t.Errorf("有上传时应拒绝改项目名，得到 %v", err)
	}
}
