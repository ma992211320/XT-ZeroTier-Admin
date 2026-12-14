//go:build windows

package guard

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
)

// RepairEmptyStorageACL 仅恢复已存在的 SQLite 三个文件的空
// DACL。NULL DACL、其他授权或拒绝规则均不改；不创建或改写数据库内容。
// 调用方应只在项目库打开失败后调用，并在有恢复项时至多重试一次。
func RepairEmptyStorageACL(root string) ([]string, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("项目库目录为空，无法检查数据库权限")
	}
	if err := requireStorageRepairAdmin(); err != nil {
		return nil, err
	}
	// SYSTEM 并不是这些文件的所有者。备份/还原特权配合 BACKUP_SEMANTICS
	// 使其能读取空 DACL 并恢复权限，无需先接管文件所有权。
	enableAuditPrivs()
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	systemDir := filepath.Join(abs, "_系统")
	var held []windows.Handle
	defer func() {
		for i := len(held) - 1; i >= 0; i-- {
			_ = windows.CloseHandle(held[i])
		}
	}()
	var parents []string
	for p := systemDir; ; p = filepath.Dir(p) {
		parents = append(parents, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	var repaired []string
	// 不允许路径中任何一层通过 junction/symlink 指向其他位置。目录句柄
	// 不共享删除权限，持有期间防止目录被替换后让后续文件检查走到库外。
	for i := len(parents) - 1; i >= 0; i-- {
		access := uint32(0)
		if i == 0 {
			access = windows.READ_CONTROL
		}
		h, info, err := openStorageACLTarget(parents[i], access)
		if storageACLNotExist(err) {
			return repaired, nil
		}
		if err != nil {
			return repaired, fmt.Errorf("检查数据库目录权限失败 %s: %w", parents[i], err)
		}
		held = append(held, h)
		if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return repaired, fmt.Errorf("数据库父路径不是目录: %s", parents[i])
		}
		if i == 0 {
			empty, err := storageHasEmptyDACL(h)
			if err != nil {
				return repaired, fmt.Errorf("检查数据库目录权限失败 %s: %w", systemDir, err)
			}
			if empty {
				return repaired, fmt.Errorf("数据库系统目录权限为空，请管理员手动修复目录后再启动；自动恢复仅处理数据库文件: %s", systemDir)
			}
		}
	}
	for _, name := range []string{"meta.db", "meta.db-wal", "meta.db-shm"} {
		path := filepath.Join(systemDir, name)
		h, info, err := openStorageACLTarget(path, windows.READ_CONTROL|windows.WRITE_DAC)
		if storageACLNotExist(err) {
			continue
		}
		if err != nil {
			return repaired, fmt.Errorf("检查数据库文件权限失败 %s: %w", path, err)
		}
		if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || info.NumberOfLinks > 1 {
			_ = windows.CloseHandle(h)
			return repaired, fmt.Errorf("数据库文件是目录或存在硬链接，未自动修改权限: %s", path)
		}
		changed, repairErr := restoreEmptyStorageDACL(h)
		_ = windows.CloseHandle(h)
		if repairErr != nil {
			return repaired, fmt.Errorf("恢复数据库文件空权限失败 %s: %w", path, repairErr)
		}
		if changed {
			repaired = append(repaired, path)
		}
	}
	return repaired, nil
}

func requireStorageRepairAdmin() error {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	if token.IsElevated() {
		return nil
	}
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	if user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		return nil
	}
	return fmt.Errorf("自动恢复数据库权限需要 LocalSystem 服务或已提权的管理员")
}

func storageACLNotExist(err error) bool {
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}

func openStorageACLTarget(path string, access uint32) (windows.Handle, windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, info, err
	}
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return windows.InvalidHandle, info, err
	}
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, info, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, info, fmt.Errorf("路径包含重分析点，未自动修改权限: %s", path)
	}
	return h, info, nil
}

func storageHasEmptyDACL(h windows.Handle) (bool, error) {
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false, err
	}
	acl, _, err := sd.DACL()
	if errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return false, nil // 不存在 DACL，与拒绝所有访问的空 DACL 不同。
	}
	if err != nil {
		return false, err
	}
	return acl != nil && acl.AceCount == 0, nil // NULL DACL 与有实际规则均排除。
}

func restoreEmptyStorageDACL(h windows.Handle) (bool, error) {
	empty, err := storageHasEmptyDACL(h)
	if err != nil || !empty {
		return false, err
	}
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return false, err
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false, err
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(system)
	pin.Pin(admins)
	restored, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{
		auditExplicitGrant(system, windows.NO_INHERITANCE, windows.TRUSTEE_IS_USER),
		auditExplicitGrant(admins, windows.NO_INHERITANCE, windows.TRUSTEE_IS_GROUP),
	}, nil)
	if err != nil {
		return false, err
	}
	if err := windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, restored, nil); err != nil {
		return false, err
	}
	return true, nil
}
