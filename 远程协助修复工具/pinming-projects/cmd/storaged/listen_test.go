package main

import (
	"net"
	"slices"
	"testing"

	"pinming-projects/internal/winsys"
)

func TestListenCoversZT(t *testing.T) {
	if !listenCoversZT("", nil, "") {
		t.Fatal("没有虚拟网地址时视为覆盖")
	}
	if listenCoversZT("127.0.0.1", []string{"127.0.0.1"}, "192.168.70.101") {
		t.Fatal("只听回环不应覆盖虚拟网")
	}
	if !listenCoversZT("192.168.70.101", []string{"192.168.70.101", "127.0.0.1"}, "192.168.70.101") {
		t.Fatal("ListenIP 已是虚拟网应覆盖")
	}
	if !listenCoversZT("127.0.0.1", []string{"10.1.1.2", "127.0.0.1"}, "10.1.1.2") {
		t.Fatal("监听列表含虚拟网应覆盖")
	}
	if !needRebindListen("127.0.0.1", []string{"127.0.0.1"}, "192.168.70.101") {
		t.Fatal("应重绑")
	}
	if needRebindListen("192.168.70.101", nil, "192.168.70.101") {
		t.Fatal("已对齐不应重绑")
	}
}

func TestBindAddrs(t *testing.T) {
	got := bindAddrs(nil, nil)
	if !slices.Equal(got, []string{"127.0.0.1"}) {
		t.Fatalf("%v", got)
	}
	zt := []winsys.ZTAddr{
		{IP: net.ParseIP("10.60.1.81")},
		{IP: net.ParseIP("10.147.0.81")},
		{IP: net.ParseIP("10.60.1.81")},
		{IP: net.IPv4zero},
	}
	got = bindAddrs(zt, []string{"192.168.1.10", "10.60.1.81", "127.0.0.1", "", "192.168.1.10"})
	want := []string{"10.60.1.81", "10.147.0.81", "192.168.1.10", "127.0.0.1"}
	if !slices.Equal(got, want) {
		t.Fatalf("bindAddrs = %v, want %v", got, want)
	}
	got = bindAddrs(nil, []string{"10.0.0.5"})
	if !slices.Equal(got, []string{"10.0.0.5", "127.0.0.1"}) {
		t.Fatalf("没虚拟网也能只走局域网: %v", got)
	}
}

func TestFirewallRemote(t *testing.T) {
	adapters := []winsys.ZTAddr{
		{IP: net.ParseIP("10.60.1.81"), CIDR: "10.60.1.0/24"},
		{IP: net.ParseIP("10.60.1.82"), CIDR: "10.60.1.82/24"},
		{IP: net.ParseIP("10.147.0.81"), CIDR: "10.147.0.0/24"},
		{IP: net.ParseIP("10.147.0.82"), CIDR: "0.0.0.0/0"},
		{IP: net.ParseIP("10.147.0.82"), CIDR: "10.147.8.0/24"},
		{IP: net.ParseIP("127.0.0.1"), CIDR: "127.0.0.0/8"},
	}
	cases := []struct {
		zt   []winsys.ZTAddr
		lan  bool
		want string
	}{
		{nil, false, ""},
		{adapters, false, "10.147.0.0/24,10.60.1.0/24"},
		{adapters, true, "10.147.0.0/24,10.60.1.0/24,LocalSubnet"},
		{nil, true, "LocalSubnet"},
	}
	for _, c := range cases {
		if got := firewallRemote(c.zt, c.lan); got != c.want {
			t.Errorf("firewallRemote(%q,%v)=%q want %q", c.zt, c.lan, got, c.want)
		}
	}
	if !sameAddrSet([]string{"a", "b"}, []string{"b", "a"}) || sameAddrSet([]string{"a"}, []string{"a", "b"}) {
		t.Error("sameAddrSet")
	}
}

func TestNetIsPrivate(t *testing.T) {
	if !netIsPrivate("") || !netIsPrivate("Private") || !netIsPrivate("专用") {
		t.Fatal("空或专用应通过")
	}
	if netIsPrivate("Public") || netIsPrivate("公用") {
		t.Fatal("公用不应通过")
	}
}
