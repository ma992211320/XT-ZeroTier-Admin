package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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
		ZeroTierAddrs: []string{"192.168.70.101"},
		Status: proto.ServerStatus{
			ListenIP:    "127.0.0.1",
			ListenAddrs: []string{"127.0.0.1"},
			APIPort:     7820,
		},
	}
	if connectMemberProblem(o) == "" {
		t.Fatal("只听回环应提示成员连不上")
	}
	o.ZeroTierAddrs = []string{"10.147.0.81", "10.60.1.81"}
	o.Status.ListenIP = "10.60.1.81" // 旧主地址仍在状态中，当前监听列表才是实际结果。
	o.Status.ListenAddrs = []string{"127.0.0.1", "10.147.0.81"}
	if problem := connectMemberProblem(o); !strings.Contains(problem, "未监听虚拟网地址 10.60.1.81") {
		t.Fatalf("应提示第二个网络未监听：%q", problem)
	}
}

func TestMissingZeroTierListenersUsesLegacyPrimaryAddress(t *testing.T) {
	got := missingZeroTierListeners(proto.ServerStatus{ListenIP: "10.147.0.81"}, []string{"10.147.0.81", "10.60.1.81"})
	if !slices.Equal(got, []string{"10.60.1.81"}) {
		t.Fatalf("缺少的监听地址 = %v", got)
	}
}

func TestHelloFailuresProbesEveryZeroTierAddress(t *testing.T) {
	ips := []string{"10.147.0.81", "10.60.1.81"}
	got := helloFailures(ips, 7820, 1200*time.Millisecond, func(ip string, port int, timeout time.Duration) error {
		if port != 7820 || timeout != 1200*time.Millisecond {
			return fmt.Errorf("探测端口或超时错误")
		}
		if ip == ips[0] {
			return nil
		}
		return fmt.Errorf("未响应")
	})
	if !slices.Equal(got, []string{"10.60.1.81（未响应）"}) {
		t.Fatalf("探测失败地址 = %v", got)
	}
}
