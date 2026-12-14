package boxrelaydriver

import (
	"errors"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestSetupFailurePreservesSystemCodeWithoutPath(t *testing.T) {
	source := &os.PathError{Op: "open", Path: "private-path", Err: syscall.Errno(5)}
	err := &SetupFailure{Stage: "driver_load", Cause: source}
	var code syscall.Errno
	if err.Error() != "driver_load" || !errors.As(err, &code) || code != 5 {
		t.Fatal("setup failure lost its stage or numeric error")
	}
}

func TestCaptureScope(t *testing.T) {
	local := netip.MustParseAddr("10.8.0.2")
	p := netip.MustParseAddr("10.8.0.7")
	f, err := Filter(9, local, []netip.Addr{p})
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"outbound", "tcp", "!impostor", "ifIdx == 9", "ip.SrcAddr == 10.8.0.2", "ip.DstAddr == 10.8.0.7"} {
		if !strings.Contains(f, term) {
			t.Error(term)
		}
	}
	for _, bad := range []netip.Addr{local, netip.MustParseAddr("255.255.255.255"), netip.IPv6Loopback()} {
		if _, err := Filter(9, local, []netip.Addr{bad}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestLargeRosterIsPartitionedWithoutOverlap(t *testing.T) {
	peers := make([]netip.Addr, 255)
	for i := range peers {
		peers[i] = netip.AddrFrom4([4]byte{10, 22, byte(i), 9})
	}
	filters, err := Filters(7, netip.MustParseAddr("10.21.0.1"), peers)
	if err != nil || len(filters) != 9 {
		t.Fatal(len(filters), err)
	}
	all := strings.Join(filters, " ")
	for _, p := range peers {
		if strings.Count(all, "ip.DstAddr == "+p.String()) != 1 {
			t.Fatal(p)
		}
	}
	for _, f := range filters {
		if strings.Count(f, "ip.DstAddr") > 30 {
			t.Fatal("oversized filter")
		}
	}
}
