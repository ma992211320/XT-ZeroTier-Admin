package pmclient

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

// 两个回环地址同端口：127.0.0.1 当 ZeroTier 主地址，127.0.0.2 当局域网地址。
type routeLab struct {
	slowZT        atomic.Bool // 测速时让这条线慢下来
	slowLAN       atomic.Bool
	port          int
	ztHits        atomic.Int64
	lanHits       atomic.Int64
	zt, lan       *http.Server
	lanLn         net.Listener
	cli           *Client
	devID, secret string
}

func newRouteLab(t *testing.T, lanStore *store.Store) *routeLab {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir()) // RefreshRoute 会存配置，别写到真实目录
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := srv.New(srv.Config{Store: st, Version: "test", AdminToken: "ADMIN"})
	lab := &routeLab{devID: "dev1", secret: store.NewSecret()}

	ztLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	lab.port = ztLn.Addr().(*net.TCPAddr).Port
	lab.lanLn, err = net.Listen("tcp", net.JoinHostPort("127.0.0.2", strconv.Itoa(lab.port)))
	if err != nil {
		t.Skip("本机不能监听 127.0.0.2:", err)
	}
	count := func(n *atomic.Int64, slow *atomic.Bool, h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			if slow.Load() && r.URL.Path == "/api/route/speed" {
				time.Sleep(400 * time.Millisecond)
			}
			h.ServeHTTP(w, r)
		})
	}
	lab.zt = &http.Server{Handler: count(&lab.ztHits, &lab.slowZT, s.Routes())}
	lanHandler := s.Routes()
	if lanStore != nil {
		// 局域网地址上是另一台储存端（冒充者或别的办公室同网段的机器）
		lanHandler = srv.New(srv.Config{Store: lanStore, Version: "test", AdminToken: "X"}).Routes()
	}
	lab.lan = &http.Server{Handler: count(&lab.lanHits, &lab.slowLAN, lanHandler)}
	go lab.zt.Serve(ztLn)
	go lab.lan.Serve(lab.lanLn)
	t.Cleanup(func() { lab.zt.Close(); lab.lan.Close() })

	lab.cli = New(&Config{Host: "127.0.0.1", Port: lab.port, DeviceID: lab.devID, Secret: lab.secret})
	if _, err := lab.cli.Register(); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeviceStatus(lab.devID, "approved", ""); err != nil {
		t.Fatal(err)
	}

	oldLocal, oldOK := localAddrsFn, lanIPOK
	localAddrsFn = func() []winsys.ZTAddr {
		return []winsys.ZTAddr{{Iface: "以太网", IP: net.ParseIP("127.0.0.9").To4(), CIDR: "127.0.0.0/8"}}
	}
	lanIPOK = func(net.IP) bool { return true }
	t.Cleanup(func() { localAddrsFn, lanIPOK = oldLocal, oldOK })
	return lab
}

func TestRouteSwitchesToLANAfterProof(t *testing.T) {
	lab := newRouteLab(t, nil)
	lab.slowZT.Store(true)
	if mode, _ := lab.cli.Route(); mode != "zt" {
		t.Fatal("一开始应走主地址")
	}
	lab.cli.RefreshRoute(context.Background(), []string{"127.0.0.2/8"}, true)
	mode, host := lab.cli.Route()
	if mode != "lan" || host != "127.0.0.2" {
		t.Fatalf("验过身份应切到局域网，got %s %s", mode, host)
	}
	z0, l0 := lab.ztHits.Load(), lab.lanHits.Load()
	for i := 0; i < 3; i++ {
		if _, err := lab.cli.HelloCtx(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if lab.lanHits.Load()-l0 != 3 || lab.ztHits.Load() != z0 {
		t.Fatalf("请求应全部走局域网: zt +%d lan +%d", lab.ztHits.Load()-z0, lab.lanHits.Load()-l0)
	}
	if got := lab.cli.cfg.LANAddrs; len(got) != 1 || got[0] != "127.0.0.2/8" {
		t.Errorf("应记下局域网地址供下次用: %v", got)
	}

	// 局域网断了：请求不报错，当场回到主地址
	lab.lan.Close()
	if _, err := lab.cli.HelloCtx(context.Background()); err != nil {
		t.Fatalf("局域网断开后应自动走 ZeroTier: %v", err)
	}
	if mode, _ := lab.cli.Route(); mode != "zt" {
		t.Fatal("局域网断开后应回到 zt")
	}
}

func TestRouteRejectsOtherServerOnLAN(t *testing.T) {
	other, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lab := newRouteLab(t, other)
	// 冒充者也「注册」了同一个设备 ID，但不知道真正的令牌
	if err := other.UpdateSettings(func(*store.Settings) {}); err != nil {
		t.Fatal(err)
	}
	lab.cli.RefreshRoute(context.Background(), []string{"127.0.0.2/8"}, true)
	if mode, _ := lab.cli.Route(); mode != "zt" {
		t.Fatal("局域网地址上不是本储存端，不能切过去")
	}
	if lab.lanHits.Load() != 1 {
		t.Errorf("对冒充者只应发一次验身份请求（不带令牌），got %d", lab.lanHits.Load())
	}
}

func TestLANCandidates(t *testing.T) {
	local := []winsys.ZTAddr{
		{Iface: "以太网", IP: net.ParseIP("192.168.1.20").To4(), CIDR: "192.168.1.0/24"},
		{Iface: "vEthernet (WSL)", IP: net.ParseIP("172.20.0.1").To4(), CIDR: "172.20.0.0/16"},
	}
	got := lanCandidates([]string{
		"192.168.1.10/24", // 同网段
		"192.168.2.10/24", // 不同网段
		"192.168.1.20/24", // 本机自己
		"172.20.0.5/16",   // 只和虚拟网卡同段
		"10.0.0.1/8",      // 本机没有这个网段
		"garbage",
	}, local)
	if len(got) != 1 || got[0] != "192.168.1.10" {
		t.Fatalf("got %v", got)
	}
}

// 自动挑最快的线路：哪条测速快走哪条，用户不用管
func TestRoutePicksFastest(t *testing.T) {
	lab := newRouteLab(t, nil)
	lab.slowZT.Store(true)
	lab.cli.RefreshRoute(context.Background(), []string{"127.0.0.2/8"}, true)
	if mode, _ := lab.cli.Route(); mode != "lan" {
		t.Fatal("局域网快应走局域网")
	}

	lab.slowZT.Store(false)
	lab.slowLAN.Store(true)
	lab.cli.RefreshRoute(context.Background(), []string{"127.0.0.2/8"}, true)
	if mode, _ := lab.cli.Route(); mode != "zt" {
		t.Fatal("局域网反而慢（比如走了慢的无线）应留在 ZeroTier")
	}
}

// 授权一次，哪条线都能用：在虚拟网上批准，走局域网时不用再批
func TestApprovalWorksOnEveryRoute(t *testing.T) {
	lab := newRouteLab(t, nil)
	lab.slowZT.Store(true)
	if _, err := lab.cli.Shares(); err != nil {
		t.Fatalf("虚拟网上已批准: %v", err)
	}
	lab.cli.RefreshRoute(context.Background(), []string{"127.0.0.2/8"}, true)
	l0 := lab.lanHits.Load()
	if _, err := lab.cli.Shares(); err != nil {
		t.Fatalf("局域网上不应要求再批准: %v", err)
	}
	rr, err := lab.cli.Register()
	if err != nil || rr.Status != "approved" {
		t.Fatalf("局域网上注册查询应仍是已批准: %+v %v", rr, err)
	}
	if lab.lanHits.Load()-l0 < 2 {
		t.Fatal("这些请求应走局域网")
	}
}

// 切换储存端：上一台的局域网线路作废；别家的任务暂停，切回来自动继续
func TestSwitchServerResetsRouteAndHoldsTasks(t *testing.T) {
	lab := newRouteLab(t, nil)
	lab.slowZT.Store(true)
	c := lab.cli
	c.NoteServer(proto.DiscoverReply{InstallID: "A", ServerName: "一号库", LANAddrs: []string{"127.0.0.2/8"}})
	c.RefreshRoute(context.Background(), []string{"127.0.0.2/8"}, true)
	if mode, _ := c.Route(); mode != "lan" {
		t.Fatal("前提：一号库走局域网")
	}
	q := NewQueue(c, nil)
	q.mu.Lock()
	q.tasks["t1"] = Task{ID: "t1", Kind: "upload", Name: "a", LocalPath: "/nonexist", Server: "A"}
	q.items["t1"] = &Progress{ID: "t1", State: "waiting"}
	q.mu.Unlock()

	two := KnownServer{InstallID: "B", Name: "二号库", Host: "127.0.0.1", Port: lab.port}
	c.cfg.Servers = append(c.cfg.Servers, two)
	if err := c.UseServer(two, "", 0); err != nil {
		t.Fatal(err)
	}
	if mode, _ := c.Route(); mode != "zt" {
		t.Fatal("换了储存端，上一台的局域网线路不能再用")
	}
	if c.ServerKey() != "B" || len(c.cfg.LANAddrs) != 0 {
		t.Fatalf("应换成二号库的身份: %s %v", c.ServerKey(), c.cfg.LANAddrs)
	}
	q.ServerChanged()
	if p := q.items["t1"]; p.State != "paused" || p.Message != "属于「一号库」，切回后自动继续" {
		t.Fatalf("一号库的任务应暂停: %+v", p)
	}

	var one KnownServer
	for _, s := range c.KnownServers() {
		if s.InstallID == "A" {
			one = s
		}
	}
	if err := c.UseServer(one, "", 0); err != nil {
		t.Fatal(err)
	}
	if !sameStrings(c.cfg.LANAddrs, []string{"127.0.0.2/8"}) {
		t.Fatalf("切回一号库应带回它的局域网地址: %v", c.cfg.LANAddrs)
	}
	q.ServerChanged()
	q.mu.Lock()
	held := q.held["t1"]
	st := q.items["t1"].State
	q.mu.Unlock()
	if held || st == "paused" && q.items["t1"].Message != "本机文件已不在" {
		t.Fatalf("切回后应自动继续: held=%v state=%s", held, st)
	}
}
