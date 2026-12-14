package srv

import (
	"net"
	"testing"

	"pinming-projects/internal/winsys"
)

func TestDiscoveryHostUsesActiveListenerForPeerNetwork(t *testing.T) {
	zt := []winsys.ZTAddr{
		{IP: net.ParseIP("10.147.0.81"), CIDR: "10.147.0.0/24"},
		{IP: net.ParseIP("10.60.1.81"), CIDR: "10.60.1.0/24"},
	}
	lan := []winsys.ZTAddr{{IP: net.ParseIP("192.168.3.10"), CIDR: "192.168.3.0/24"}}
	for _, tc := range []struct {
		peer      string
		listening []string
		want      string
	}{
		{"10.147.0.62", []string{"10.147.0.81", "10.60.1.81"}, "10.147.0.81"},
		{"10.60.1.62", []string{"10.147.0.81", "10.60.1.81"}, "10.60.1.81"},
		{"10.60.1.62", []string{"10.147.0.81", "127.0.0.1"}, ""},
		{"192.168.3.100", []string{"10.60.1.81", "192.168.3.10"}, "10.60.1.81"},
		{"192.168.3.100", []string{"192.168.3.10", "127.0.0.1"}, "192.168.3.10"},
		{"192.168.3.100", []string{"127.0.0.1"}, ""},
	} {
		if got := discoveryHost(net.ParseIP(tc.peer), zt, lan, tc.listening); got != tc.want {
			t.Errorf("for %s with %v: got %q, want %q", tc.peer, tc.listening, got, tc.want)
		}
	}
}
