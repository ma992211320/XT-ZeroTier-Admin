package meshdesk

import (
	"net"
	"net/http"
	"testing"
	"time"
)

func TestTimezoneXTConnectionIgnoresNodeLabelAndBackgroundClash(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range interfaces {
		addresses, _ := iface.Addrs()
		for _, address := range addresses {
			network, ok := address.(*net.IPNet)
			if !ok || network.IP.To4() == nil || network.IP.IsLoopback() {
				continue
			}
			// Supply the verified interface mapping normally obtained from
			// ZeroTier discovery; an empty mapping correctly refuses fallback.
			const networkID = "fixture-network"
			platform := &winPlatform{clashPID: 12345, zeroTierRoutes: zeroTierRoutes{
				ifaces: map[string]string{networkID: iface.Name},
			}}
			client, owner, err := platform.timeZoneClient(routeStatus{Active: true, Mode: "smart", NetworkID: networkID, Gateway: network.IP.String(), Label: "日本"})
			if err != nil || owner != "xt" {
				t.Fatal(owner, err)
			}
			defer client.CloseIdleConnections()
			if transport, ok := client.Transport.(*http.Transport); !ok || transport.Proxy != nil {
				t.Fatal("XT geolocation can fall back to environment proxy")
			}
			return
		}
	}
	t.Skip("no IPv4 interface available")
}
func TestTimezoneDiscardsChangedOrExpiredRoute(t *testing.T) {
	before := routeStatus{Active: true, Mode: "smart", Gateway: "192.168.43.243", NetworkID: "network", Since: "session", UpdatedAt: time.Now().UTC().Format(time.RFC3339), Label: "任意自定义名称"}
	after := before
	after.Label = "日本"
	if !sameTimeZoneRoute(before, after) {
		t.Fatal("label should not determine location")
	}
	after.Mode = "clash"
	if sameTimeZoneRoute(before, after) {
		t.Fatal("owner changed")
	}
	after = before
	after.UpdatedAt = time.Now().Add(-2 * time.Minute).Format(time.RFC3339)
	if sameTimeZoneRoute(before, after) {
		t.Fatal("stale route")
	}
	after = before
	after.Gateway = "192.168.43.191"
	if sameTimeZoneRoute(before, after) {
		t.Fatal("exit changed")
	}
}
