package main

import (
	"strings"
	"testing"
)

func TestListenCoversZT(t *testing.T) {
	if !listenCoversZT("", nil, "") {
		t.Fatal("没有虚拟网地址时视为覆盖")
	}
	if listenCoversZT("127.0.0.1", []string{"127.0.0.1"}, "192.168.42.101") {
		t.Fatal("只听回环不应覆盖虚拟网")
	}
	if !listenCoversZT("192.168.42.101", []string{"192.168.42.101", "127.0.0.1"}, "192.168.42.101") {
		t.Fatal("ListenIP 已是虚拟网应覆盖")
	}
	if !listenCoversZT("127.0.0.1", []string{"10.1.1.2", "127.0.0.1"}, "10.1.1.2") {
		t.Fatal("监听列表含虚拟网应覆盖")
	}
	if !needRebindListen("127.0.0.1", []string{"127.0.0.1"}, "192.168.42.101") {
		t.Fatal("应重绑")
	}
	if needRebindListen("192.168.42.101", nil, "192.168.42.101") {
		t.Fatal("已对齐不应重绑")
	}
}

func TestBindAddrs(t *testing.T) {
	got := bindAddrs("", nil)
	if len(got) != 1 || got[0] != "127.0.0.1" {
		t.Fatalf("%v", got)
	}
	got = bindAddrs("192.168.42.8", nil)
	if len(got) != 2 || got[0] != "192.168.42.8" || got[1] != "127.0.0.1" {
		t.Fatalf("%v", got)
	}
	got = bindAddrs("192.168.42.8", []string{"192.168.1.10", "127.0.0.1"})
	if strings.Join(got, ",") != "192.168.42.8,192.168.1.10,127.0.0.1" {
		t.Fatalf("%v", got)
	}
	got = bindAddrs("", []string{"10.0.0.5"})
	if strings.Join(got, ",") != "10.0.0.5,127.0.0.1" {
		t.Fatalf("没虚拟网也能只走局域网: %v", got)
	}
}

func TestFirewallRemote(t *testing.T) {
	cases := []struct {
		zt   string
		lan  bool
		want string
	}{
		{"", false, ""},
		{"192.168.42.0/24", false, "192.168.42.0/24"},
		{"192.168.42.0/24", true, "192.168.42.0/24,LocalSubnet"},
		{"", true, "LocalSubnet"},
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
