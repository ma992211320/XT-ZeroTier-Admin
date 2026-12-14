package srv

import (
	"net"
	"net/http"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

func TestRouteProve(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	secret := h.approvedDevice("dev1", nil)
	nonce := "0123456789abcdef0123456789abcdef"

	code, resp := h.do(http.MethodPost, "/api/route/prove", "", proto.RouteProveReq{DeviceID: "dev1", Nonce: nonce})
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("prove: %d %+v", code, resp)
	}
	var out proto.RouteProveResp
	h.into(resp, &out)
	if out.MAC != RouteProveMAC(store.HashToken(secret), nonce) {
		t.Fatal("应答应能用令牌明文复算")
	}

	// 不认识的设备：给随机值，两次不同，不泄露设备是否存在
	_, r1 := h.do(http.MethodPost, "/api/route/prove", "", proto.RouteProveReq{DeviceID: "nobody", Nonce: nonce})
	_, r2 := h.do(http.MethodPost, "/api/route/prove", "", proto.RouteProveReq{DeviceID: "nobody", Nonce: nonce})
	var a, b proto.RouteProveResp
	h.into(r1, &a)
	h.into(r2, &b)
	if !r1.Success || a.MAC == "" || a.MAC == b.MAC {
		t.Fatalf("未知设备应回随机值: %+v %+v", a, b)
	}

	if code, _ := h.do(http.MethodPost, "/api/route/prove", "", proto.RouteProveReq{DeviceID: "dev1", Nonce: "short"}); code != http.StatusBadRequest {
		t.Fatalf("随机数太短应拒绝: %d", code)
	}
}

func TestHelloLANAddrs(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	old := lanAddrsFn
	lanAddrsFn = func() []winsys.ZTAddr {
		return []winsys.ZTAddr{
			{Iface: "以太网", IP: net.ParseIP("192.168.1.10").To4(), CIDR: "192.168.1.0/24"},
			{Iface: "WLAN", IP: net.ParseIP("10.0.0.8").To4(), CIDR: "10.0.0.0/8"},
		}
	}
	defer func() { lanAddrsFn = old }()
	s := h.srvObj()

	// 只报真正在监听的地址
	s.mu.Lock()
	s.listenAddrs = []string{"192.168.42.5", "192.168.1.10", "127.0.0.1"}
	s.mu.Unlock()
	if got := s.lanAddrs(); len(got) != 1 || got[0] != "192.168.1.10/24" {
		t.Fatalf("lanAddrs = %v", got)
	}
	_, resp := h.do(http.MethodGet, "/api/hello", "", nil)
	var rep proto.DiscoverReply
	h.into(resp, &rep)
	if len(rep.LANAddrs) != 1 {
		t.Fatalf("hello 应带局域网地址: %+v", rep.LANAddrs)
	}

	// 关掉开关就不报
	h.st.UpdateSettings(func(st *store.Settings) { st.LANDirectOff = true })
	if got := s.lanAddrs(); len(got) != 0 {
		t.Fatalf("关闭后不应报: %v", got)
	}
}

// 用户端每 5 秒用注册接口问一次批没批：已注册设备带对密钥不能被限频，
// 否则一两分钟后就提示「申请太频繁」，界面还误报储存端下线
func TestRegisterPollingNotRateLimited(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	secret := h.approvedDevice("poller", nil)
	for i := 0; i < 60; i++ {
		code, resp := h.do(http.MethodPost, "/api/register", "", map[string]any{
			"deviceId": "poller", "machine": "PC", "user": "u", "secret": secret,
		})
		if code != http.StatusOK || !resp.Success {
			t.Fatalf("第 %d 次轮询被拦: %d %s", i+1, code, resp.Message)
		}
	}
	// 新设备申请仍然限频（同一来源 10 分钟 20 次）
	limited := false
	for i := 0; i < 25; i++ {
		code, _ := h.do(http.MethodPost, "/api/register", "", map[string]any{
			"deviceId": "new-" + string(rune('a'+i)), "machine": "PC", "user": "u", "secret": store.NewSecret(),
		})
		if code == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("新设备刷申请应被限频")
	}
	// 拿错密钥冒用已批准设备也算申请，照样限频
	code, _ := h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": "poller", "machine": "PC", "user": "u", "secret": store.NewSecret(),
	})
	if code != http.StatusTooManyRequests {
		t.Fatalf("错密钥应计入限频: %d", code)
	}
}
