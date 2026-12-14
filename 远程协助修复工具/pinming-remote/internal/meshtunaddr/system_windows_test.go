package meshtunaddr

import (
	"golang.org/x/sys/windows"
	"net/netip"
	"testing"
	"unsafe"
)

func TestWindowsIPHelperLayoutsAndReadOnlyInventory(t *testing.T) {
	if unsafe.Sizeof(windows.MibUnicastIpAddressRow{}) != 80 || unsafe.Offsetof(windows.MibUnicastIpAddressTable{}.Table) != 8 {
		t.Fatal("Windows IP Helper structure layout mismatch")
	}
	prefixes, entries, err := Occupied()
	if err != nil {
		t.Fatal(err)
	}
	if len(prefixes) != len(entries) {
		t.Fatal("inventory mismatch")
	}
	for i, entry := range entries {
		prefix, err := netip.ParsePrefix(entry.Prefix)
		if err != nil || !Relevant(prefix) || prefix != prefixes[i] {
			t.Fatal(entry, err)
		}
	}
	t.Logf("read-only native inventory succeeded: %d relevant address/route entries", len(entries))
}
