package meshtransport

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These compile-time assertions protect the ABI used with the three native
// IP Helper procedures not wrapped by x/sys/windows.
var _ [104 - unsafe.Sizeof(windows.MibIpForwardRow2{})]byte
var _ [unsafe.Sizeof(windows.MibIpForwardRow2{}) - 104]byte
var _ [44 - unsafe.Offsetof(windows.MibIpForwardRow2{}.NextHop)]byte
var _ [unsafe.Offsetof(windows.MibIpForwardRow2{}.NextHop) - 44]byte
var _ [84 - unsafe.Offsetof(windows.MibIpForwardRow2{}.Metric)]byte
var _ [unsafe.Offsetof(windows.MibIpForwardRow2{}.Metric) - 84]byte

func TestNativeRouteEncodingIdentity(t *testing.T) {
	r := Route{"8.8.8.8/32", "192.168.3.1", 18, 180, 1, 3}
	row, err := rowFor(r)
	if err != nil {
		t.Fatal(err)
	}
	actual, ok := readRoute(row)
	if !ok || actual != r {
		t.Fatal(actual, ok)
	}
	if row.Publish != 0 || row.Immortal != 0 || row.SitePrefixLength != 0 {
		t.Fatal("unexpected native route settings")
	}
	r.Prefix = "192.168.110.125/32"
	if _, err := rowFor(r); err == nil {
		t.Fatal("must not create a camera route")
	}
}
