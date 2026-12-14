//go:build windows

package guard

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"pinming-projects/internal/winsys"
)

func TestLockDownRepairsEmptyFileACL(t *testing.T) {
	if !winsys.IsAdmin() {
		t.Skip("需要管理员权限测试系统目录 ACL")
	}
	dir := filepath.Join(t.TempDir(), "_系统")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "meta.db")
	want := []byte("数据库内容必须保留")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setSystemAccess(path, false) })
	if SystemDirLocked(path) {
		t.Fatal("空 DACL 不能显示为加固成功")
	}
	if err := LockDownSystemDir(dir); err != nil {
		t.Fatal(err)
	}
	if !SystemDirLocked(dir) || !SystemDirLocked(path) {
		t.Fatal("目录与已有数据库文件都应拥有 SYSTEM、管理员授权")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(want) {
		t.Fatalf("权限修复后内容改变或不可读: %q %v", got, err)
	}
}
