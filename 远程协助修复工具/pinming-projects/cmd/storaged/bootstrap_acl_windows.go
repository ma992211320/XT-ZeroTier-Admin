//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/sys/windows"

	"pinming-projects/internal/winsys"
)

// restrictToAdmins 用 SID 写 DACL：SYSTEM + Administrators + 当前用户。
// 不用 icacls 英文组名或 DOMAIN\中文用户，避免整条命令失败或只留下 SYSTEM。
func restrictToAdmins(dir string) {
	enableTakeOwnership()
	if err := applyProtectedFullControl(dir, true); err != nil {
		log.Printf("收紧 %s 权限失败: %v", dir, err)
	}
	for _, f := range []string{bootstrapPath(), bootstrapPath() + ".tmp"} {
		if _, err := os.Stat(f); err == nil {
			if err := applyProtectedFullControl(f, false); err != nil {
				log.Printf("收紧 %s 权限失败: %v", f, err)
			}
		}
	}
}

// repairBootstrapACL 接管引导目录和 storaged.json，用 SID 重写 ACL。
// 成功条件：已有文件必须能读；没有文件则目录必须能写。只写探针对目录不够。
func repairBootstrapACL() error {
	enableTakeOwnership()
	dir := filepath.Dir(bootstrapPath())
	_ = os.MkdirAll(dir, 0o700)
	path := bootstrapPath()

	// 不带 /D Y：中文系统上 Y/N 对不上「是/否」，takeown 会直接失败。
	_, _ = winsys.RunHidden(30*time.Second, "takeown", "/F", dir, "/R", "/A")
	if _, err := os.Stat(path); err == nil {
		_, _ = winsys.RunHidden(20*time.Second, "takeown", "/F", path, "/A")
	}

	if err := applyProtectedFullControl(dir, true); err != nil {
		return fmt.Errorf("设置目录权限失败: %w", err)
	}
	if _, err := os.Stat(path); err == nil {
		if err := applyProtectedFullControl(path, false); err != nil {
			return fmt.Errorf("设置 storaged.json 权限失败: %w", err)
		}
		if _, err := os.ReadFile(path); err != nil {
			return fmt.Errorf("storaged.json 仍不可读: %w", err)
		}
		return nil
	}
	probe := path + ".probe"
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("目录仍不可写: %w", err)
	}
	_ = os.Remove(probe)
	return nil
}

func enableTakeOwnership() {
	for _, name := range []string{
		"SeTakeOwnershipPrivilege",
		"SeRestorePrivilege",
		"SeBackupPrivilege",
	} {
		_ = enablePrivilege(name)
	}
}

func enablePrivilege(name string) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr(name), &luid); err != nil {
		return err
	}
	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{{
			Luid:       luid,
			Attributes: windows.SE_PRIVILEGE_ENABLED,
		}},
	}
	return windows.AdjustTokenPrivileges(tok, false, &tp, 0, nil, nil)
}

func applyProtectedFullControl(path string, inherit bool) error {
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return err
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	user, err := currentUserSID()
	if err != nil {
		return err
	}
	inh := uint32(windows.NO_INHERITANCE)
	if inherit {
		inh = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(system)
	pinner.Pin(admins)
	pinner.Pin(user)
	entries := []windows.EXPLICIT_ACCESS{
		explicitGrant(system, inh, windows.TRUSTEE_IS_USER),
		explicitGrant(admins, inh, windows.TRUSTEE_IS_GROUP),
		explicitGrant(user, inh, windows.TRUSTEE_IS_USER),
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	_ = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION, admins, nil, nil, nil)
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil)
}

func explicitGrant(sid *windows.SID, inherit uint32, kind windows.TRUSTEE_TYPE) windows.EXPLICIT_ACCESS {
	return windows.EXPLICIT_ACCESS{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       inherit,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  kind,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}
}

func currentUserSID() (*windows.SID, error) {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &tok); err != nil {
		return nil, err
	}
	defer tok.Close()
	tu, err := tok.GetTokenUser()
	if err != nil {
		return nil, err
	}
	return tu.User.Sid.Copy()
}

func discardUnreadableBootstrap() error {
	path := bootstrapPath()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	enableTakeOwnership()
	_ = applyProtectedFullControl(path, false)
	bak := path + ".broken"
	_ = os.Remove(bak)
	if err := os.Rename(path, bak); err != nil {
		if err2 := os.Remove(path); err2 != nil {
			return fmt.Errorf("无法移走损坏的引导文件: %v / %v", err, err2)
		}
	}
	return nil
}
