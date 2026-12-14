package meshdns

import (
	"os"
	"testing"
)

// Opt-in native read-only check: validates the native Windows IP Helper/registry query
// on Windows. Does not change adapters, browser policies, or the DNS cache.
func TestWindowsAdapterDiscovery(t *testing.T) {
	if os.Getenv("XT_DNS_NATIVE_READ_TEST") != "1" {
		t.Skip("set XT_DNS_NATIVE_READ_TEST=1 on Windows")
	}
	t.Log("adapter discovery backend: Windows IP Helper (fix02)")
	adapters, err := (WindowsSystem{}).Adapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) == 0 {
		t.Fatal("no physical or virtual network adapters were discovered")
	}
	for _, a := range adapters {
		t.Logf("%s %s active=%v DNS=%v DHCP=%v", a.ID, a.Name, a.Active, a.Servers, a.DHCP)
	}
}
