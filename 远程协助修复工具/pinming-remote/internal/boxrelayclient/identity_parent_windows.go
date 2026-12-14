package boxrelayclient

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type ParentACLStatus string

const (
	ParentACLReady       ParentACLStatus = "DIR_READY"
	ParentACLOpen        ParentACLStatus = "DIR_OPEN"
	ParentACLDescriptor  ParentACLStatus = "DIR_READ_ACL"
	ParentACLPermissions ParentACLStatus = "DIR_ACL_OTHER"
	ParentACLOwner       ParentACLStatus = "DIR_OWNER_OTHER"
	ParentACLCanRepair   ParentACLStatus = "DIR_OWNER_CURRENT_ADMIN"
	ParentACLFixed       ParentACLStatus = "DIR_OWNER_REPAIRED"
	ParentACLWrite       ParentACLStatus = "DIR_OWNER_WRITE_FAILED"
	ParentACLRestored    ParentACLStatus = "DIR_OWNER_ROLLED_BACK"
	ParentACLRestoreErr  ParentACLStatus = "DIR_OWNER_ROLLBACK_FAILED"
)

const parentSecurity = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION

// Change only the current elevated account's ownership of a directory whose
// access rules already match the safe ZeroTier installer pattern.
func parentACLPlan(sd *windows.SECURITY_DESCRIPTOR, caller *windows.SID) ParentACLStatus {
	if verifySigningDescriptor(sd, true) == nil {
		return ParentACLReady
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return ParentACLDescriptor
	}
	if trustedSID(owner) {
		return ParentACLPermissions
	}
	if caller == nil || !owner.Equals(caller) {
		return ParentACLOwner
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return ParentACLDescriptor
	}
	const basicDirectoryRights = 0x1201bf // metadata, traversal, and creation, without deletion or ACL control
	const inheritFlags = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE | windows.INHERITED_ACE
	var system, admin bool
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return ParentACLPermissions
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if sid.IsWellKnown(windows.WinCreatorOwnerSid) && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		if ace.Header.AceFlags&^inheritFlags != 0 {
			return ParentACLPermissions
		}
		if sid.IsWellKnown(windows.WinLocalSystemSid) {
			system = system || ace.Mask&0x1200a9 == 0x1200a9
		} else if sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			admin = admin || ace.Mask&0x1200a9 == 0x1200a9
		} else if !trustedSID(sid) && !((sid.IsWellKnown(windows.WinWorldSid) || sid.IsWellKnown(windows.WinBuiltinUsersSid)) && ace.Mask&^basicDirectoryRights == 0) {
			return ParentACLPermissions
		}
	}
	if !system || !admin {
		return ParentACLPermissions
	}
	return ParentACLCanRepair
}

// CheckIdentityParent inspects the two fixed data directories in order. An
// empty repairTarget inspects without changing them. A target is used only
// after the administrator has reviewed the proposed ownership change.
func CheckIdentityParent(repairTarget string) (ParentACLStatus, string) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	vol := filepath.VolumeName(base)
	if err != nil || !filepath.IsAbs(base) || len(vol) != 2 || vol[1] != ':' {
		return ParentACLOpen, "ProgramData"
	}
	drive, _ := windows.UTF16PtrFromString(vol + `\`)
	if windows.GetDriveType(drive) != windows.DRIVE_FIXED {
		return ParentACLOpen, "ProgramData"
	}
	name, err := windows.UTF16PtrFromString(base)
	if err != nil {
		return ParentACLOpen, "ProgramData"
	}
	root, err := windows.CreateFile(name, windows.FILE_TRAVERSE|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return ParentACLOpen, "ProgramData"
	}
	defer windows.CloseHandle(root)
	if validateStateObject(root, true, false) != nil {
		return ParentACLOpen, "ProgramData"
	}
	token := windows.GetCurrentProcessToken()
	if !token.IsElevated() {
		return ParentACLWrite, "ProgramData"
	}
	user, err := token.GetTokenUser()
	if err != nil {
		return ParentACLDescriptor, "ProgramData"
	}
	parent := root
	for _, dir := range []struct{ child, path string }{{"ZeroTier", "ZeroTier"}, {"One", `ZeroTier\One`}} {
		h, err := openStateChildHandle(parent, dir.child, true, windows.READ_CONTROL)
		if err != nil {
			return ParentACLOpen, dir.path
		}
		defer windows.CloseHandle(h)
		if validateStateObject(h, true, false) != nil {
			return ParentACLOpen, dir.path
		}
		sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, parentSecurity)
		if err != nil || sd == nil {
			return ParentACLDescriptor, dir.path
		}
		if status := parentACLPlan(sd, user.User.Sid); status != ParentACLReady {
			if status == ParentACLCanRepair && repairTarget == dir.path {
				status = applyParentOwner(parent, dir.child, h, user.User.Sid)
			}
			return status, dir.path
		}
		parent = h
	}
	return ParentACLReady, ""
}

func applyParentOwner(parent windows.Handle, child string, observed windows.Handle, caller *windows.SID) ParentACLStatus {
	var token windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_ADJUST_PRIVILEGES, &token) != nil {
		return ParentACLWrite
	}
	defer token.Close()
	// SeRestorePrivilege permits assigning the administrator group and
	// permits putting the old owner back if verification fails.
	var privilege windows.LUID
	name, _ := windows.UTF16PtrFromString("SeRestorePrivilege")
	if windows.LookupPrivilegeValue(nil, name, &privilege) != nil {
		return ParentACLWrite
	}
	wanted := windows.Tokenprivileges{PrivilegeCount: 1}
	wanted.Privileges[0] = windows.LUIDAndAttributes{Luid: privilege, Attributes: windows.SE_PRIVILEGE_ENABLED}
	var previous windows.Tokenprivileges
	var size uint32
	const previousSize = uint32(unsafe.Sizeof(previous))
	adjust := windows.NewLazySystemDLL("advapi32.dll").NewProc("AdjustTokenPrivileges")
	adjusted, _, status := adjust.Call(uintptr(token), 0, uintptr(unsafe.Pointer(&wanted)), uintptr(previousSize), uintptr(unsafe.Pointer(&previous)), uintptr(unsafe.Pointer(&size)))
	if adjusted == 0 || status != windows.ERROR_SUCCESS {
		return ParentACLWrite
	}
	defer windows.AdjustTokenPrivileges(token, false, &previous, 0, nil, nil)
	h, err := openStateChildHandle(parent, child, true, windows.READ_CONTROL|windows.WRITE_OWNER)
	if err != nil {
		return ParentACLWrite
	}
	defer windows.CloseHandle(h)
	if validateStateObject(h, true, false) != nil || !sameDirectory(observed, h) {
		return ParentACLOpen
	}
	original, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, parentSecurity)
	if err != nil || original == nil {
		return ParentACLDescriptor
	}
	if status := parentACLPlan(original, caller); status != ParentACLCanRepair {
		return status
	}
	_, originalRules, ok := strings.Cut(original.String(), "D:")
	if !ok || originalRules == "" {
		return ParentACLDescriptor
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil || windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, admins, nil, nil, nil) != nil {
		return ParentACLWrite
	}
	fresh, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, parentSecurity)
	if err == nil && fresh != nil {
		owner, _, ownerErr := fresh.Owner()
		_, rules, _ := strings.Cut(fresh.String(), "D:")
		if ownerErr == nil && owner != nil && owner.Equals(admins) && rules == originalRules && verifySigningDescriptor(fresh, true) == nil {
			return ParentACLFixed
		}
	}
	if windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, caller, nil, nil, nil) != nil {
		return ParentACLRestoreErr
	}
	return ParentACLRestored
}

func sameDirectory(a, b windows.Handle) bool {
	var first, second windows.ByHandleFileInformation
	return windows.GetFileInformationByHandle(a, &first) == nil && windows.GetFileInformationByHandle(b, &second) == nil &&
		first.VolumeSerialNumber == second.VolumeSerialNumber && first.FileIndexHigh == second.FileIndexHigh && first.FileIndexLow == second.FileIndexLow
}
