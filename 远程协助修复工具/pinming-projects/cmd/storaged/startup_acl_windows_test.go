//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"pinming-projects/internal/store"
)

func requireStartupACLAdmin(t *testing.T) {
	t.Helper()
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if !token.IsElevated() && !user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		t.Skip("需要已提权的管理员或 LocalSystem 验证数据库启动自动恢复")
	}
}

func setStartupTestDACL(t *testing.T, path, sddl string) {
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

func startupTestSDDL(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

func makeStartupTestLibrary(t *testing.T) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "项目库")
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettings(func(settings *store.Settings) {
		settings.ServerName = "自动恢复前保存的项目库"
	}); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, store.SysDir, store.DBFile)
}

func TestOpenStorageWithRepairRecoversEmptyDatabaseACL(t *testing.T) {
	requireStartupACLAdmin(t)
	root, db := makeStartupTestLibrary(t)
	for _, path := range []string{db, db + "-wal", db + "-shm"} {
		// SQLite 关闭最后一个连接时可能删除 sidecar。空 sidecar 是有效的
		// SQLite 初始状态，此处仅补齐缺少的测试文件，不写入已有数据库。
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := os.Stat(path); err == nil {
				setStartupTestDACL(t, path, "D:P(A;;FA;;;SY)(A;;FA;;;BA)")
			}
		})
		setStartupTestDACL(t, path, "D:P")
	}
	if st, err := store.Open(root); err == nil {
		_ = st.Close()
		t.Fatal("空数据库 DACL 必须能复现普通启动失败")
	}
	st, repaired, err := openStorageWithRepair(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if len(repaired) != 3 {
		t.Fatalf("应自动修复三个数据库文件，无需手动点击: %v", repaired)
	}
	if got := st.Settings().ServerName; got != "自动恢复前保存的项目库" {
		t.Fatalf("恢复后应保留真实数据库数据: %q", got)
	}
}

func TestOpenStorageWithRepairKeepsNonemptyDeniedACL(t *testing.T) {
	requireStartupACLAdmin(t)
	root, db := makeStartupTestLibrary(t)
	t.Cleanup(func() { setStartupTestDACL(t, db, "D:P(A;;FA;;;SY)(A;;FA;;;BA)") })
	setStartupTestDACL(t, db, "D:P(D;;FA;;;WD)")
	before := startupTestSDDL(t, db)
	st, repaired, err := openStorageWithRepair(root)
	if st != nil {
		_ = st.Close()
		t.Fatal("明确拒绝访问时不应绕过规则打开项目库")
	}
	if err == nil || len(repaired) != 0 || !strings.Contains(err.Error(), "数据库") {
		t.Fatalf("应保留启动失败且不自动改非空规则: %v %v", repaired, err)
	}
	if after := startupTestSDDL(t, db); before != after {
		t.Fatalf("明确拒绝访问的 ACL 被修改: %s -> %s", before, after)
	}
}
