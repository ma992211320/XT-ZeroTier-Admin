package boxrelayclient

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestIdentityParentOwnerPlan(t *testing.T) {
	const callerSID = "S-1-5-21-100-200-300-1001"
	const msiACL = "D:AR(A;OICI;FA;;;SY)(A;OICI;0x1301bf;;;BA)(A;OICI;0x1200a9;;;WD)"
	caller, err := windows.StringToSid(callerSID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, sddl string
		want       ParentACLStatus
	}{
		{"MSI system owner", "O:SY" + msiACL, ParentACLReady},
		{"MSI administrator group owner", "O:BA" + msiACL, ParentACLReady},
		{"current administrator owns MSI dir", "O:" + callerSID + msiACL, ParentACLCanRepair},
		{"current administrator with common inherited users", "O:" + callerSID + msiACL + "(A;ID;0x116;;;BU)(A;OICIIOID;FA;;;CO)", ParentACLCanRepair},
		{"foreign owner", "O:S-1-5-21-100-200-300-1002" + msiACL, ParentACLOwner},
		{"ordinary users may delete children", "O:" + callerSID + msiACL + "(A;;0x40;;;BU)", ParentACLPermissions},
		{"ordinary users may change DACL", "O:SY" + msiACL + "(A;;0x40000;;;BU)", ParentACLPermissions},
		{"custom deny", "O:" + callerSID + msiACL + "(D;;0x1;;;BU)", ParentACLPermissions},
		{"explicit grant to old owner", "O:" + callerSID + msiACL + "(A;;FA;;;" + callerSID + ")", ParentACLPermissions},
		{"absent service rights", "O:" + callerSID + "D:(A;;FA;;;BA)", ParentACLPermissions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.sddl)
			if err != nil {
				t.Fatal(err)
			}
			if got := parentACLPlan(sd, caller); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
