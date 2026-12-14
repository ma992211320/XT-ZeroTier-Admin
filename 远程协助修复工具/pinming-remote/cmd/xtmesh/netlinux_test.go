package main

import (
	"reflect"
	"testing"
)

func TestParseDefaultRoutes(t *testing.T) {
	out := `default via 192.168.42.243 dev ztyf7vf7wt metric 9000
default via 10.1.20.1 dev eth0 proto dhcp src 10.1.20.14 metric 100
default dev XTMesh scope link
default via 172.17.0.1 dev docker0 linkdown`
	got := parseDefaultRoutes(out)
	want := []defRoute{{GW: "10.1.20.1", Dev: "eth0", Metric: 100}, {GW: "192.168.42.243", Dev: "ztyf7vf7wt", Metric: 9000}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestIsTunnelDev(t *testing.T) {
	for dev, want := range map[string]bool{"ztyf7vf7wt": true, "XTMesh": true, "tun0": true, "Meta": true, "eth0": false, "ens33": false, "docker0": false} {
		if isTunnelDev(dev) != want {
			t.Errorf("isTunnelDev(%q) != %v", dev, want)
		}
	}
}

func TestParseNameservers(t *testing.T) {
	conf := "# This is /run/systemd/resolve/resolv.conf\nnameserver 183.60.83.19\nnameserver 127.0.0.53\nnameserver fe80::1\nnameserver 183.60.82.98\nsearch .\n"
	if got := parseNameservers(conf); !reflect.DeepEqual(got, []string{"183.60.83.19", "183.60.82.98"}) {
		t.Fatalf("got %v", got)
	}
}
