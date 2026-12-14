package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scanUploadOnce(t *testing.T, s *Store, dev, shareID, name, data string, overwrite bool) (string, bool) {
	t.Helper()
	id, _, _, err := s.InitScanUpload(dev, shareID, "", name, int64(len(data)))
	if err != nil {
		t.Fatalf("InitScanUpload: %v", err)
	}
	if err := s.WriteChunk(id, 0, strings.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	got, archived, err := s.CommitUpload(id, 3, overwrite)
	if err != nil {
		t.Fatalf("CommitUpload: %v", err)
	}
	return got, archived
}

func TestScanOverwriteArchivesOld(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "智谷")
	if err := os.WriteFile(filepath.Join(ext, "合同.pdf"), []byte("原始扫描件"), 0o644); err != nil {
		t.Fatal(err)
	}

	name, archived := scanUploadOnce(t, s, "dev", sh.ID, "合同.pdf", "被覆盖的新内容", true)
	if name != "合同.pdf" || !archived {
		t.Fatalf("覆盖应存档旧文件: name=%s archived=%v", name, archived)
	}
	if b, _ := os.ReadFile(filepath.Join(ext, "合同.pdf")); string(b) != "被覆盖的新内容" {
		t.Fatalf("新内容没落到原位: %q", b)
	}
	dir := s.SysPath(VersionsDir, ScanVersionDir, sh.ID, "合同.pdf")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("存档目录应有 1 份: %v %v", entries, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, entries[0].Name())); string(b) != "原始扫描件" {
		t.Fatalf("存档内容不是旧文件: %q", b)
	}
	if _, err := os.Stat(filepath.Join(ext, "合同.pdf"+scanTmpSuffix)); !os.IsNotExist(err) {
		t.Fatal("临时文件没清掉")
	}

	// 连续覆盖只保留 keep(3) 份
	for _, v := range []string{"v2", "v3", "v4", "v5"} {
		scanUploadOnce(t, s, "dev", sh.ID, "合同.pdf", "内容"+v, true)
	}
	entries, _ = os.ReadDir(dir)
	if len(entries) != 3 {
		t.Fatalf("应只保留 3 份存档，实际 %d", len(entries))
	}
}

func TestScanTempHiddenFromList(t *testing.T) {
	s := newTestStore(t)
	sh, ext := mustScanShare(t, s, "智谷")
	_ = os.WriteFile(filepath.Join(ext, "a.pdf"+scanTmpSuffix), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(ext, "b.pdf"), []byte("x"), 0o644)
	list, err := s.ListScan(sh.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if IsScanTempName(e.Name) {
			t.Fatalf("临时文件不应出现在列表: %+v", e)
		}
	}
}

func TestUploadSessionBoundToDevice(t *testing.T) {
	s := newTestStore(t)
	sh, p := mustShareProject(t, s)
	a, _, _, err := s.InitUpload("devA", sh.ID, p.ID, "初审", "报告.docx", 4)
	if err != nil {
		t.Fatal(err)
	}
	b, _, _, err := s.InitUpload("devB", sh.ID, p.ID, "初审", "报告.docx", 4)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("两台设备传同一落点同大小文件应各用各的会话")
	}
	if err := s.CheckUploadOwner(a, "devA"); err != nil {
		t.Fatalf("本设备应通过: %v", err)
	}
	if err := s.CheckUploadOwner(a, "devB"); !errors.Is(err, ErrUploadNotFound) {
		t.Fatalf("别的设备应被拒: %v", err)
	}
	// 同一设备重传命中同一会话（断点续传不受影响）
	a2, _, _, _ := s.InitUpload("devA", sh.ID, p.ID, "初审", "报告.docx", 4)
	if a2 != a {
		t.Fatal("同设备重传应接上原会话")
	}
}

func TestRegisterPendingCapAndRevokedReapply(t *testing.T) {
	s := newTestStore(t)
	sh, _ := mustShareProject(t, s)
	for i := 0; i < MaxPendingDevices; i++ {
		if _, err := s.Register("d"+itoa(i), "PC", "u", "10.0.0.1", "secret"+itoa(i)); err != nil {
			t.Fatalf("第 %d 台注册失败: %v", i, err)
		}
	}
	if _, err := s.Register("overflow", "PC", "u", "10.0.0.1", "x"); !errors.Is(err, ErrTooManyPending) {
		t.Fatalf("超过上限应拒绝: %v", err)
	}

	// 批准并给权限，再吊销；换密钥重申请：回到待批准、权限清空、带提示
	if err := s.SetDeviceStatus("d0", "approved", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPerms("d0", map[string]Perm{sh.ID: {Download: true, Upload: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceStatus("d0", "revoked", ""); err != nil {
		t.Fatal(err)
	}
	d, err := s.Register("d0", "PC", "u", "10.0.0.9", "new-secret")
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "pending" || len(d.Perms) != 0 || !strings.Contains(d.Note, "曾被吊销") {
		t.Fatalf("吊销后重申请: status=%s perms=%v note=%q", d.Status, d.Perms, d.Note)
	}
}
