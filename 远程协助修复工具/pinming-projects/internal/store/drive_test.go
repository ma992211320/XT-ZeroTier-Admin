package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func putDrive(t *testing.T, s *Store, deviceID string, accountID int, rel, body string) {
	t.Helper()
	id, chunks, _, err := s.InitDriveUpload(deviceID, accountID, rel, int64(len(body)))
	if err != nil {
		t.Fatalf("InitDriveUpload %s: %v", rel, err)
	}
	if chunks != 1 {
		t.Fatalf("期望 1 块，得到 %d", chunks)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader([]byte(body))); err != nil {
		t.Fatalf("WriteChunk: %v", err)
	}
	if _, _, err := s.CommitDriveUpload(id); err != nil {
		t.Fatalf("CommitDriveUpload: %v", err)
	}
}

func TestDriveOnDefault(t *testing.T) {
	s := newTestStore(t)
	if !s.Settings().DriveOn() {
		t.Fatal("缺省应开启网盘")
	}
	if err := s.UpdateSettings(func(st *Settings) {
		st.DriveQuota = 3 << 30
		st.DriveDisabled = true
	}); err != nil {
		t.Fatal(err)
	}
	if s.Settings().DriveOn() {
		t.Fatal("关闭后不应开放")
	}
	s2, err := Open(s.Root())
	if err != nil {
		t.Fatal(err)
	}
	if s2.Settings().DriveOn() || s2.Settings().DriveQuota != 3<<30 {
		t.Fatalf("落盘后开关或配额不对: %+v", s2.Settings())
	}
	if err := s2.UpdateSettings(func(st *Settings) { st.DriveDisabled = false }); err != nil {
		t.Fatal(err)
	}
	if !s2.Settings().DriveOn() || s2.Settings().DriveQuota != 3<<30 {
		t.Fatal("再打开不应改配额")
	}
}

func TestDrivePathSafety(t *testing.T) {
	s := newTestStore(t)
	for _, rel := range []string{"..", "../x", "a/../../x", `_系统/x`, `a\\..\\b`, ""} {
		if _, _, err := s.DriveAbs(3, rel); err == nil {
			t.Errorf("非法路径 %q 必须拒绝", rel)
		}
	}
	if _, _, err := s.DriveAbs(0, "a.txt"); !errors.Is(err, ErrDriveNoAccount) {
		t.Errorf("accountId=0 应拒绝，得到 %v", err)
	}
	if _, _, err := s.DriveAbs(3, "~$报告.docx"); !errors.Is(err, ErrDriveJunk) {
		t.Errorf("Office 锁文件应拒绝，得到 %v", err)
	}
	if _, _, err := s.DriveAbs(3, "desktop.ini"); !errors.Is(err, ErrDriveJunk) {
		t.Errorf("desktop.ini 应拒绝，得到 %v", err)
	}
	if _, _, err := s.DriveAbs(3, "foo.tmp"); !errors.Is(err, ErrDriveJunk) {
		t.Errorf("*.tmp 应拒绝，得到 %v", err)
	}
	full, norm, err := s.DriveAbs(3, "资料/报告.docx")
	if err != nil || norm != "资料/报告.docx" {
		t.Fatalf("合法路径失败: %s %v", norm, err)
	}
	if !strings.Contains(full, filepath.Join("3", "资料", "报告.docx")) {
		t.Errorf("落点不在账号目录下: %s", full)
	}
}

func TestDriveQuotaAndVersions(t *testing.T) {
	s := newTestStore(t)
	if err := s.UpdateSettings(func(st *Settings) { st.DriveQuota = 20 }); err != nil {
		t.Fatal(err)
	}

	putDrive(t, s, "dev-a", 9, "a.txt", "1234567890") // 10 字节
	if _, _, _, err := s.InitDriveUpload("dev-a", 9, "b.txt", 15); !errors.Is(err, ErrDriveQuota) {
		t.Fatalf("超配额应拒绝，得到 %v", err)
	}
	// 覆盖同文件：净增量不超则可
	putDrive(t, s, "dev-a", 9, "a.txt", "abcdefghijXXXX") // 14，替换 10
	list, err := s.ListDrive(9)
	if err != nil || len(list) != 1 {
		t.Fatalf("覆盖后应仍是 1 个文件: %v %+v", err, list)
	}
	vers, err := s.ListDriveVersions(9, "a.txt")
	if err != nil || len(vers) != 1 {
		t.Fatalf("覆盖应进版本库: %v %+v", err, vers)
	}
	if err := s.RestoreDriveVersion(vers[0].ID); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(mustDriveAbs(t, s, 9, "a.txt"))
	if err != nil || string(b) != "1234567890" {
		t.Fatalf("还原后内容不对: %q %v", b, err)
	}
}

func TestDriveCommitSkipsSameAndEmpty(t *testing.T) {
	s := newTestStore(t)
	putDrive(t, s, "dev-a", 11, "a.txt", "hello")
	id, _, _, err := s.InitDriveUpload("dev-a", 11, "a.txt", 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader([]byte("hello"))); err != nil {
		t.Fatal(err)
	}
	_, archived, err := s.CommitDriveUpload(id)
	if err != nil || archived {
		t.Fatalf("同内容不应归档: archived=%v err=%v", archived, err)
	}
	vers, err := s.ListDriveVersions(11, "a.txt")
	if err != nil || len(vers) != 0 {
		t.Fatalf("同内容不应进网盘版本库: %+v %v", vers, err)
	}

	id, _, _, err = s.InitDriveUpload("dev-a", 11, "a.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
	_, archived, err = s.CommitDriveUpload(id)
	if err != nil || archived {
		t.Fatalf("空覆盖非空不应归档: archived=%v err=%v", archived, err)
	}
	got, err := os.ReadFile(mustDriveAbs(t, s, 11, "a.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("空覆盖后应保持原内容: %q %v", got, err)
	}

	putDrive(t, s, "dev-a", 12, "b.txt", "")
	id, _, _, err = s.InitDriveUpload("dev-a", 12, "b.txt", 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(id, 0, bytes.NewReader([]byte("real"))); err != nil {
		t.Fatal(err)
	}
	_, archived, err = s.CommitDriveUpload(id)
	if err != nil || archived {
		t.Fatalf("替换空占位不应归档: archived=%v err=%v", archived, err)
	}
	got, err = os.ReadFile(mustDriveAbs(t, s, 12, "b.txt"))
	if err != nil || string(got) != "real" {
		t.Fatalf("替换空占位后内容不对: %q %v", got, err)
	}
}

func TestDriveRecycleSeparate(t *testing.T) {
	s := newTestStore(t)
	putDrive(t, s, "dev-a", 4, "del.txt", "bye")
	if err := s.DeleteDrive(4, "del.txt", "张三"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DriveFilePath(4, "del.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后当前文件应不在: %v", err)
	}
	key := filepath.Join(s.SysPath(DriveDir, DriveRecycleDir, "4"))
	ents, err := os.ReadDir(key)
	if err != nil || len(ents) != 1 {
		t.Fatalf("应进网盘回收站: %v %v", err, ents)
	}
	if _, err := os.Stat(s.SysPath(RecycleDir, ents[0].Name())); err == nil {
		t.Fatal("网盘删除不得进项目回收站")
	}
	if err := s.PurgeDriveRecycle(4); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(key); !os.IsNotExist(err) {
		t.Fatal("清空后网盘回收站目录应不在")
	}
	if err := s.PurgeDriveRecycle(4); err != nil {
		t.Fatalf("再清一次应成功: %v", err)
	}
}

func TestDriveLockMutexRenewTimeout(t *testing.T) {
	s := newTestStore(t)
	putDrive(t, s, "dev-a", 8, "表.xlsx", "x")

	if _, err := s.LockDrive(8, "表.xlsx", "dev-a", "PC-A", "张三"); err != nil {
		t.Fatal(err)
	}
	_, err := s.LockDrive(8, "表.xlsx", "dev-b", "PC-B", "李四")
	if !errors.Is(err, ErrDriveLocked) {
		t.Fatalf("他设备加锁应失败: %v", err)
	}
	if !strings.Contains(err.Error(), "张三") || !strings.Contains(err.Error(), "PC-A") {
		t.Fatalf("锁冲突应带姓名和机器: %v", err)
	}
	if _, _, _, err := s.InitDriveUpload("dev-b", 8, "表.xlsx", 1); !errors.Is(err, ErrDriveLocked) {
		t.Fatalf("他设备上传应 拒绝: %v", err)
	}
	if _, err := s.LockDrive(8, "表.xlsx", "dev-a", "PC-A", "张三"); err != nil {
		t.Fatalf("同设备续租应成功: %v", err)
	}
	if _, err := s.HeartbeatDrive(8, "表.xlsx", "dev-a"); err != nil {
		t.Fatal(err)
	}

	oldTTL := DriveLockTTL
	DriveLockTTL = 20 * time.Millisecond
	defer func() { DriveLockTTL = oldTTL }()
	time.Sleep(40 * time.Millisecond)
	if n := s.PurgeStaleDriveLocks(); n != 1 {
		t.Fatalf("超时锁应被清掉，得到 %d", n)
	}
	if _, err := s.LockDrive(8, "表.xlsx", "dev-b", "PC-B", "李四"); err != nil {
		t.Fatalf("超时后他设备应能加锁: %v", err)
	}
}

func TestDriveListIncludesDirsAndMkdir(t *testing.T) {
	s := newTestStore(t)
	putDrive(t, s, "dev-a", 4, "资料/报告/a.txt", "hello")
	if err := s.MkdirDrive(4, "空夹"); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListDrive(4)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range list {
		got[f.Path] = f.IsDir
	}
	if !got["资料"] || !got["资料/报告"] {
		t.Fatalf("应列出父目录: %+v", list)
	}
	if got["资料/报告/a.txt"] {
		t.Fatalf("文件不应标成目录: %+v", list)
	}
	if !got["空夹"] {
		t.Fatalf("空夹应出现: %+v", list)
	}
	if err := s.DeleteDrive(4, "资料", "测"); err != nil {
		t.Fatal(err)
	}
	list, err = s.ListDrive(4)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		if f.Path == "资料" || strings.HasPrefix(f.Path, "资料/") {
			t.Fatalf("删夹后不应残留 %s", f.Path)
		}
	}
}

func TestDriveListSkipsJunkAndHashes(t *testing.T) {
	s := newTestStore(t)
	putDrive(t, s, "dev-a", 2, "ok.txt", "hello")
	root := must(s.driveAccountDir(2))
	_ = os.WriteFile(filepath.Join(root, "Thumbs.db"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "~$ok.docx"), []byte("x"), 0o644)
	list, err := s.ListDrive(2)
	if err != nil || len(list) != 1 || list[0].Path != "ok.txt" || list[0].SHA256 == "" {
		t.Fatalf("清单应只有正式文件且带哈希: %v %+v", err, list)
	}
}

func TestSetDeviceProfileKeepsNameCompat(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Register("d1", "PC", "u", "1.1.1.1", NewSecret()); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceAccountName("d1", "王五"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceProfile("d1", "王五", 42); err != nil {
		t.Fatal(err)
	}
	d, err := s.DeviceByID("d1")
	if err != nil || d.AccountName != "王五" || d.AccountID != 42 {
		t.Fatalf("profile 没写上: %+v %v", d, err)
	}
}

func mustDriveAbs(t *testing.T, s *Store, accountID int, rel string) string {
	t.Helper()
	full, _, err := s.DriveAbs(accountID, rel)
	if err != nil {
		t.Fatal(err)
	}
	return full
}

func TestDriveQuotaForAndOverride(t *testing.T) {
	s := newTestStore(t)
	if got := s.DriveQuotaFor(1); got != DefaultDriveQuota {
		t.Fatalf("旧配置无字段应为 10 GB，得到 %d", got)
	}
	n, err := DriveQuotaBytesFromGB(50)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDriveQuota(4, n, false); err != nil {
		t.Fatal(err)
	}
	if s.DriveQuotaFor(4) != n {
		t.Fatalf("账号覆盖应为 50 GB，得到 %d", s.DriveQuotaFor(4))
	}
	if s.DriveQuotaFor(5) != DefaultDriveQuota {
		t.Fatalf("未覆盖账号应仍是默认: %d", s.DriveQuotaFor(5))
	}
	if err := s.SetDriveQuota(4, 0, true); err != nil {
		t.Fatal(err)
	}
	if s.DriveQuotaFor(4) != DefaultDriveQuota {
		t.Fatalf("取消覆盖后应回默认: %d", s.DriveQuotaFor(4))
	}
	if _, err := DriveQuotaBytesFromGB(0.01); err == nil {
		t.Fatal("过小应拒绝")
	}
	if err := s.SetDriveQuota(0, 20, false); err == nil {
		t.Fatal("默认配额过小应拒绝")
	}
}

func TestDriveQuotaShrinkKeepsFiles(t *testing.T) {
	s := newTestStore(t)
	if err := s.UpdateSettings(func(st *Settings) { st.DriveQuota = 100 }); err != nil {
		t.Fatal(err)
	}
	putDrive(t, s, "dev-a", 3, "keep.txt", "1234567890")
	if err := s.UpdateSettings(func(st *Settings) { st.DriveQuota = 5 }); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.InitDriveUpload("dev-a", 3, "more.txt", 3); !errors.Is(err, ErrDriveQuota) {
		t.Fatalf("改小后新上传应拒绝: %v", err)
	}
	b, err := os.ReadFile(mustDriveAbs(t, s, 3, "keep.txt"))
	if err != nil || string(b) != "1234567890" {
		t.Fatalf("改小不得删已有文件: %q %v", b, err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
