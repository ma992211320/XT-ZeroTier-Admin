package boxrelayclient

import (
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

type IdentityACLStatus string

const (
	IdentityACLReady       IdentityACLStatus = "READY"
	IdentityACLRepairable  IdentityACLStatus = "FILE_READ_GRANT"
	IdentityACLRepaired    IdentityACLStatus = "REPAIRED"
	IdentityACLDirectory   IdentityACLStatus = "PARENT_ACL"
	IdentityACLUnavailable IdentityACLStatus = "FILE_OPEN"
	IdentityACLOwner       IdentityACLStatus = "FILE_OWNER"
	IdentityACLOther       IdentityACLStatus = "FILE_ACL_OTHER"
	IdentityACLApplyFailed IdentityACLStatus = "ACL_WRITE_FAILED"
	IdentityACLRestored    IdentityACLStatus = "ACL_VERIFICATION_ROLLED_BACK"
	IdentityACLRollbackErr IdentityACLStatus = "ACL_ROLLBACK_FAILED"
)

// Only the read/execute allow entries inherited from the ZeroTier MSI (or
// converted into explicit entries by ZeroTier) are eligible for removal.
// A different ACL requires inspection, even if changing it might make signing work.
func identityACLPlan(sd *windows.SECURITY_DESCRIPTOR) (IdentityACLStatus, []uint32) {
	owner, _, err := sd.Owner()
	if err != nil || !trustedSID(owner) {
		return IdentityACLOwner, nil
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return IdentityACLOther, nil
	}
	if verifySigningDescriptor(sd, false) == nil {
		return IdentityACLReady, nil
	}
	const readExecute = windows.ACCESS_MASK(0x1200a9)
	var remove []uint32
	var systemRead bool
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE ||
			ace.Header.AceFlags&^windows.INHERITED_ACE != 0 {
			return IdentityACLOther, nil
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if trustedSID(sid) {
			if sid.IsWellKnown(windows.WinLocalSystemSid) && ace.Mask&(windows.FILE_READ_DATA|windows.GENERIC_READ|windows.GENERIC_ALL) != 0 {
				systemRead = true
			}
			continue
		}
		if (sid.IsWellKnown(windows.WinWorldSid) || sid.IsWellKnown(windows.WinBuiltinUsersSid)) && ace.Mask != 0 && ace.Mask&^readExecute == 0 {
			if ace.Mask&windows.FILE_READ_DATA != 0 {
				remove = append(remove, i)
			}
			continue
		}
		return IdentityACLOther, nil
	}
	if !systemRead || len(remove) == 0 {
		return IdentityACLOther, nil
	}
	return IdentityACLRepairable, remove
}

var deleteIdentityACE = windows.NewLazySystemDLL("advapi32.dll").NewProc("DeleteAce")

// CheckIdentityACL uses metadata-only handles and never reads identity bytes.
// Passing repair=true can only remove the known broad read grants on identity.secret.
func CheckIdentityACL(repair bool) IdentityACLStatus {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return IdentityACLDirectory
	}
	home, err := openStateDirectory(base, true)
	if err != nil {
		if errors.Is(err, ErrIdentityACL) {
			return IdentityACLDirectory
		}
		return IdentityACLUnavailable
	}
	defer windows.CloseHandle(home)
	access := uint32(windows.READ_CONTROL)
	if repair {
		access |= windows.WRITE_DAC
	}
	h, err := openStateChildHandle(home, "identity.secret", false, access)
	if err != nil {
		return IdentityACLUnavailable
	}
	defer windows.CloseHandle(h)
	if validateStateObject(h, false, false) != nil {
		return IdentityACLUnavailable
	}
	const security = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, security)
	if err != nil || sd == nil {
		return IdentityACLOther
	}
	status, remove := identityACLPlan(sd)
	if !repair || status != IdentityACLRepairable {
		return status
	}
	return applyIdentityACLPlan(h, sd, remove)
}

func applyIdentityACLPlan(h windows.Handle, original *windows.SECURITY_DESCRIPTOR, remove []uint32) IdentityACLStatus {
	// Duplicate the descriptor in memory so a failed verification can restore
	// the original DACL and its inheritance setting. The owner is never changed.
	modified, err := identityACLWithoutGrants(original, remove)
	if err != nil {
		return IdentityACLApplyFailed
	}
	newACL, _, _ := modified.DACL()
	control, _, err := original.Control()
	if err != nil {
		return IdentityACLApplyFailed
	}
	oldACL, _, err := original.DACL()
	if err != nil {
		return IdentityACLApplyFailed
	}
	const dacl windows.SECURITY_INFORMATION = windows.DACL_SECURITY_INFORMATION
	if windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, dacl|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, newACL, nil) != nil {
		return IdentityACLApplyFailed
	}
	runtime.KeepAlive(modified)
	if fresh, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|dacl); err == nil && fresh != nil {
		if current, _, err := fresh.Control(); err == nil && current&windows.SE_DACL_PROTECTED != 0 && verifySigningDescriptor(fresh, false) == nil {
			return IdentityACLRepaired
		}
	}
	flags := dacl | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	if control&windows.SE_DACL_PROTECTED != 0 {
		flags = dacl | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	err = windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, flags, nil, nil, oldACL, nil)
	runtime.KeepAlive(original)
	if err != nil {
		return IdentityACLRollbackErr
	}
	return IdentityACLRestored
}

func identityACLWithoutGrants(original *windows.SECURITY_DESCRIPTOR, remove []uint32) (*windows.SECURITY_DESCRIPTOR, error) {
	absolute, err := original.ToAbsolute()
	if err != nil {
		return nil, err
	}
	modified, err := absolute.ToSelfRelative()
	if err != nil {
		return nil, err
	}
	dacl, _, err := modified.DACL()
	if err != nil || dacl == nil {
		return nil, ErrIdentityACL
	}
	for i := len(remove) - 1; i >= 0; i-- {
		ok, _, _ := deleteIdentityACE.Call(uintptr(unsafe.Pointer(dacl)), uintptr(remove[i]))
		if ok == 0 {
			return nil, ErrIdentityACL
		}
	}
	// The file will stop inheriting, so retain remaining grants as explicit
	// entries with the same subjects and access masks.
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil {
			return nil, ErrIdentityACL
		}
		ace.Header.AceFlags &^= windows.INHERITED_ACE
	}
	return modified, verifySigningDescriptor(modified, false)
}
