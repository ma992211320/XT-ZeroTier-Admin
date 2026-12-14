//go:build windows

package guard

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/windows"
)

// EnsureAuditDirAccess 用 SID 给审计日志目录授予 SYSTEM、Administrators 完全控制。
// 只动这一层，不改整个 _系统。中文系统上不能依赖英文组名 Administrators。
func EnsureAuditDirAccess(dir string) error {
	if dir == "" {
		return fmt.Errorf("审计目录为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return setSystemAccess(dir, true)
}

// setSystemAccess 用语言无关的 SID 原子替换 DACL，避免先移除继承、
// 再因本地化账户名称解析失败而留下没有授权条目的对象。
func setSystemAccess(path string, directory bool) error {
	enableAuditPrivs()
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return err
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	inh := uint32(windows.NO_INHERITANCE)
	if directory {
		inh = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(system)
	pinner.Pin(admins)
	entries := []windows.EXPLICIT_ACCESS{
		auditExplicitGrant(system, inh, windows.TRUSTEE_IS_USER),
		auditExplicitGrant(admins, inh, windows.TRUSTEE_IS_GROUP),
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	_ = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION, admins, nil, nil, nil)
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil); err != nil {
		return fmt.Errorf("设置系统文件权限失败 %s: %w", path, err)
	}
	return nil
}

func auditExplicitGrant(sid *windows.SID, inherit uint32, kind windows.TRUSTEE_TYPE) windows.EXPLICIT_ACCESS {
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

func enableAuditPrivs() {
	for _, name := range []string{
		"SeTakeOwnershipPrivilege",
		"SeRestorePrivilege",
		"SeBackupPrivilege",
	} {
		_ = enableAuditPrivilege(name)
	}
}

func enableAuditPrivilege(name string) error {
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
