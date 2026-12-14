package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fixedZT 固定 ZeroTier 网段，测试不依赖本机网卡。
func fixedZT(al *allowList, cidrs ...string) {
	al.zt = nil
	for _, c := range cidrs {
		_, n, _ := net.ParseCIDR(c)
		al.zt = append(al.zt, n)
	}
	al.ztAt = time.Now().Add(time.Hour)
}

func TestAllowList(t *testing.T) {
	al, err := parseAllow("")
	if err != nil {
		t.Fatal(err)
	}
	fixedZT(al, "192.168.42.0/24")
	cases := map[string]bool{
		"127.0.0.1":       true,
		"::1":             true,
		"192.168.42.154": true,
		"192.168.1.20":    false,
		"64.89.163.91":    false,
	}
	for ip, want := range cases {
		if got := al.allowed(net.ParseIP(ip)); got != want {
			t.Errorf("allowed(%s)=%v want %v", ip, got, want)
		}
	}
	if al.allowed(nil) {
		t.Error("nil IP 不应放行")
	}
	if got := al.firewallRemote(); got != "192.168.42.0/24" {
		t.Errorf("firewallRemote=%q", got)
	}

	al2, err := parseAllow("192.168.1.0/24, 10.0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	fixedZT(al2)
	if !al2.allowed(net.ParseIP("192.168.1.20")) || !al2.allowed(net.ParseIP("10.0.0.5")) || al2.allowed(net.ParseIP("10.0.0.6")) {
		t.Error("-allow 追加网段不生效")
	}
	if got := al2.firewallRemote(); got != "192.168.1.0/24,10.0.0.5/32" {
		t.Errorf("firewallRemote=%q", got)
	}

	al3, _ := parseAllow("any")
	if !al3.allowed(net.ParseIP("8.8.8.8")) || al3.firewallRemote() != "any" {
		t.Error("-allow any 应全放行")
	}

	if _, err := parseAllow("abc"); err == nil {
		t.Error("非法 -allow 应报错")
	}

	// 没有 ZeroTier 也没有 -allow：防火墙不放行任何网段
	al4, _ := parseAllow("")
	fixedZT(al4)
	if al4.firewallRemote() != "" {
		t.Error("无可放行网段时 remoteip 应为空")
	}
}

func TestAllowWrap(t *testing.T) {
	al, _ := parseAllow("")
	fixedZT(al, "192.168.42.0/24")
	h := al.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	for addr, want := range map[string]int{"192.168.42.9:5000": 200, "203.0.113.7:5000": 403} {
		r := httptest.NewRequest("GET", "/lockinfo", nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s -> %d want %d", addr, w.Code, want)
		}
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Error("不应再发 CORS 头")
		}
	}
}
