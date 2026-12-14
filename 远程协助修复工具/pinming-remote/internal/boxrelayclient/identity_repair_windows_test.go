package boxrelayclient

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestIdentityACLRepairPlan(t *testing.T) {
	const trusted = "O:SYG:SYD:(A;;FA;;;SY)(A;;FA;;;BA)"
	for _, tc := range []struct {
		name, sddl string
		status     IdentityACLStatus
		removed    int
	}{
		{"already safe", trusted, IdentityACLReady, 0},
		{"metadata only", trusted + "(A;;0x1200a8;;;WD)", IdentityACLReady, 0},
		{"known explicit grant", trusted + "(A;;0x1200a9;;;WD)", IdentityACLRepairable, 1},
		{"known inherited grants", trusted + "(A;ID;0x1200a9;;;WD)(A;ID;0x120089;;;BU)(A;;0x80;;;WD)", IdentityACLRepairable, 2},
		{"untrusted owner", "O:BUD:(A;;FA;;;SY)", IdentityACLOwner, 0},
		{"unknown subject", trusted + "(A;;0x1200a9;;;AU)", IdentityACLOther, 0},
		{"write grant", trusted + "(A;;0x1200ab;;;WD)", IdentityACLOther, 0},
		{"custom deny", "O:SYD:(D;;0x1;;;BU)(A;;FA;;;SY)(A;;0x1200a9;;;WD)", IdentityACLOther, 0},
		{"no service access", "O:BAD:(A;;FA;;;BA)(A;;0x1200a9;;;WD)", IdentityACLOther, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.sddl)
			if err != nil {
				t.Fatal(err)
			}
			status, indices := identityACLPlan(sd)
			if status != tc.status || len(indices) != tc.removed {
				t.Fatalf("got %s with %d grants, want %s with %d", status, len(indices), tc.status, tc.removed)
			}
			if tc.removed == 0 {
				return
			}
			before := sd.String()
			fixed, err := identityACLWithoutGrants(sd, indices)
			if err != nil {
				t.Fatal(err)
			}
			if sd.String() != before {
				t.Fatal("repair plan modified the original descriptor")
			}
			if got, _ := identityACLPlan(fixed); got != IdentityACLReady {
				t.Fatalf("modified descriptor not accepted: %s", got)
			}
		})
	}
}
