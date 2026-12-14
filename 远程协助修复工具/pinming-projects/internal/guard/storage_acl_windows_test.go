//go:build windows

package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func requireStorageACLTestAdmin(t *testing.T) {
	t.Helper()
	if err := requireStorageRepairAdmin(); err != nil {
		t.Skip(err)
	}
}

func storageACLTestDirectory(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	systemDir := filepath.Join(root, "_系统")
	if err := os.Mkdir(systemDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return root, systemDir
}

func setStorageTestDACL(t *testing.T, path, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func storageTestSDDL(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

func TestRepairEmptyStorageACLRestoresDatabaseFiles(t *testing.T) {
	requireStorageACLTestAdmin(t)
	root, systemDir := storageACLTestDirectory(t)
	var paths []string
	owners := map[string]string{}
	for _, name := range []string{"meta.db", "meta.db-wal", "meta.db-shm"} {
		path := filepath.Join(systemDir, name)
		if err := os.WriteFile(path, []byte("保留内容:"+name), 0o600); err != nil {
			t.Fatal(err)
		}
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		owner, _, err := sd.Owner()
		if err != nil {
			t.Fatal(err)
		}
		owners[path] = owner.String()
		paths = append(paths, path)
		t.Cleanup(func() { _ = setSystemAccess(path, false) })
		setStorageTestDACL(t, path, "D:P")
	}
	got, err := RepairEmptyStorageACL(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(paths) {
		t.Fatalf("应恢复三个文件，得到 %v", got)
	}
	for _, path := range paths {
		if !SystemDirLocked(path) {
			t.Fatalf("文件权限未恢复: %s", path)
		}
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "保留内容:"+filepath.Base(path) {
			t.Fatalf("内容改变或不可读 %s: %q %v", path, b, err)
		}
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		owner, _, err := sd.Owner()
		if err != nil || owner.String() != owners[path] {
			t.Fatalf("不应改变所有者 %s: %v", path, err)
		}
	}
	if got, err := RepairEmptyStorageACL(root); err != nil || len(got) != 0 {
		t.Fatalf("再次检查不应修改有效权限: %v %v", got, err)
	}
}

func TestRepairEmptyStorageACLLeavesOtherDACLs(t *testing.T) {
	requireStorageACLTestAdmin(t)
	for _, sddl := range []string{"D:P(D;;FA;;;WD)", "D:NO_ACCESS_CONTROL"} {
		t.Run(sddl, func(t *testing.T) {
			root, systemDir := storageACLTestDirectory(t)
			path := filepath.Join(systemDir, "meta.db")
			if err := os.WriteFile(path, []byte("不应修改"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = setSystemAccess(path, false) })
			setStorageTestDACL(t, path, sddl)
			before := storageTestSDDL(t, path)
			if got, err := RepairEmptyStorageACL(root); err != nil || len(got) != 0 {
				t.Fatalf("非空或 NULL DACL 不应自动修改: %v %v", got, err)
			}
			if after := storageTestSDDL(t, path); before != after {
				t.Fatalf("DACL 被修改: %s -> %s", before, after)
			}
		})
	}
}

func TestRepairEmptyStorageACLWhenCallerIsNotOwner(t *testing.T) {
	requireStorageACLTestAdmin(t)
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		t.Skip("此用例需管理员进程访问 SYSTEM 所有的文件，以验证非所有者恢复")
	}
	root, systemDir := storageACLTestDirectory(t)
	path := filepath.Join(systemDir, "meta.db")
	want := []byte("非所有者恢复必须保留数据库内容")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setSystemAccess(path, false) })
	enableAuditPrivs()
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION, system, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	setStorageTestDACL(t, path, "D:P")
	// Go 1.25 的只读打开自带 BACKUP_SEMANTICS，会因已启用的备份
	// 特权而成功；使用不带该标记的读写打开，验证与 SQLite 相同的拒绝访问。
	probe, openErr := os.OpenFile(path, os.O_RDWR, 0)
	if probe != nil {
		_ = probe.Close()
	}
	if !os.IsPermission(openErr) {
		t.Fatalf("普通读写打开应被空 DACL 拒绝，得到 %v", openErr)
	}
	repaired, err := RepairEmptyStorageACL(root)
	if err != nil || len(repaired) != 1 || repaired[0] != path {
		t.Fatalf("非所有者应通过备份/还原特权恢复: %v %v", repaired, err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner.String() != system.String() {
		t.Fatalf("恢复不应接管 SYSTEM 的所有权: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(want) {
		t.Fatalf("恢复后内容改变或不可读: %q %v", got, err)
	}
}

func TestRepairEmptyStorageACLDoesNotCreateFiles(t *testing.T) {
	requireStorageACLTestAdmin(t)
	root, systemDir := storageACLTestDirectory(t)
	if got, err := RepairEmptyStorageACL(root); err != nil || len(got) != 0 {
		t.Fatalf("没有数据库时无需修复: %v %v", got, err)
	}
	entries, err := os.ReadDir(systemDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("检查不应创建文件: %v %v", entries, err)
	}
}

func TestRepairEmptyStorageACLDoesNotChangeEmptySystemDirectory(t *testing.T) {
	requireStorageACLTestAdmin(t)
	root, systemDir := storageACLTestDirectory(t)
	t.Cleanup(func() { _ = setSystemAccess(systemDir, true) })
	setStorageTestDACL(t, systemDir, "D:P")
	before := storageTestSDDL(t, systemDir)
	got, err := RepairEmptyStorageACL(root)
	if err == nil || len(got) != 0 || !strings.Contains(err.Error(), "系统目录权限为空") {
		t.Fatalf("目录空权限应给出手动处理提示: %v %v", got, err)
	}
	if after := storageTestSDDL(t, systemDir); after != before {
		t.Fatalf("自动恢复不应修改目录: %s -> %s", before, after)
	}
}

func TestRepairEmptyStorageACLDoesNotChangeOtherFiles(t *testing.T) {
	requireStorageACLTestAdmin(t)
	root, systemDir := storageACLTestDirectory(t)
	path := filepath.Join(systemDir, "other.db")
	if err := os.WriteFile(path, []byte("不是储存端数据库"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setSystemAccess(path, false) })
	setStorageTestDACL(t, path, "D:P")
	before := storageTestSDDL(t, path)
	if got, err := RepairEmptyStorageACL(root); err != nil || len(got) != 0 {
		t.Fatalf("不应修改其他文件的空权限: %v %v", got, err)
	}
	if after := storageTestSDDL(t, path); after != before {
		t.Fatalf("其他文件权限改变: %s -> %s", before, after)
	}
}

func TestRepairEmptyStorageACLRejectsReparsePath(t *testing.T) {
	requireStorageACLTestAdmin(t)
	root := t.TempDir()
	outside := t.TempDir()
	path := filepath.Join(outside, "meta.db")
	if err := os.WriteFile(path, []byte("库外内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := storageTestSDDL(t, path)
	if err := os.Symlink(outside, filepath.Join(root, "_系统")); err != nil {
		t.Skipf("系统不允许创建测试链接: %v", err)
	}
	got, err := RepairEmptyStorageACL(root)
	if err == nil || len(got) != 0 || !strings.Contains(err.Error(), "重分析点") {
		t.Fatalf("不应沿链接修改库外对象: %v %v", got, err)
	}
	if after := storageTestSDDL(t, path); before != after {
		t.Fatalf("库外文件权限改变: %s -> %s", before, after)
	}
}
