package main

import (
	"testing"

	"pinming-projects/internal/proto"
)

func TestConnectDoctorHasChecks(t *testing.T) {
	a := NewApp(&Bootstrap{})
	r := a.ConnectDoctor()
	if len(r.Checks) != 7 {
		t.Fatalf("应有 7 项，得到 %d", len(r.Checks))
	}
	ids := map[string]bool{}
	for _, c := range r.Checks {
		ids[c.ID] = true
	}
	for _, id := range []string{"admin", "service", "zerotier", "listen", "hello", "firewall", "private"} {
		if !ids[id] {
			t.Fatalf("缺少检查项 %s", id)
		}
	}
}

func TestConnectMemberProblem(t *testing.T) {
	if connectMemberProblem(Overview{ServiceAlive: true}) != "" {
		t.Fatal("无虚拟网地址不应报对外不通")
	}
	o := Overview{
		ServiceAlive:  true,
		ZeroTierAddrs: []string{"192.168.42.101"},
		Status: proto.ServerStatus{
			ListenIP:    "127.0.0.1",
			ListenAddrs: []string{"127.0.0.1"},
			APIPort:     7820,
		},
	}
	if connectMemberProblem(o) == "" {
		t.Fatal("只听回环应提示成员连不上")
	}
}
