package meshroute

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// fakeRoutes 模拟系统路由表：add 已存在报错、delete 不存在报「找不到」。
type fakeRoutes struct {
	table map[string]string // 目标 → 网关
	calls []string
	fail  string // 命中这个目标的 add 报错
}

func newFake() *fakeRoutes { return &fakeRoutes{table: map[string]string{}} }

func (f *fakeRoutes) run(args ...string) (string, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	key := args[1] + "/" + args[3]
	switch args[0] {
	case "add":
		if args[1] == f.fail {
			return "路由添加失败: 参数错误。", errors.New("exit status 1")
		}
		if _, ok := f.table[key]; ok {
			return "路由添加失败: 对象已存在。", errors.New("exit status 1")
		}
		f.table[key] = args[4]
	case "delete":
		if _, ok := f.table[key]; !ok {
			return "路由删除失败: 找不到元素。", errors.New("exit status 1")
		}
		delete(f.table, key)
	}
	return "操作完成!", nil
}

func want() Want {
	return Want{NetworkID: "1111111111000001", ExitID: 5, Label: "腾讯云", Gateway: "192.168.42.62", IfIndex: 21,
		OrigGateway: "192.168.1.1", OrigIfIndex: 7, Bypass: []string{"203.0.113.20", "198.51.100.10", "203.0.113.20"}}
}

func TestApplyAddsBypassThenSplitRoutes(t *testing.T) {
	f := newFake()
	st, err := Apply(f.run, nil, want(), "2026-10-23 20:00:00")
	if err != nil {
		t.Fatal(err)
	}
	wantTable := map[string]string{
		"0.0.0.0/128.0.0.0": "192.168.42.62", "128.0.0.0/128.0.0.0": "192.168.42.62",
		"198.51.100.10/255.255.255.255": "192.168.1.1", "203.0.113.20/255.255.255.255": "192.168.1.1",
	}
	if !reflect.DeepEqual(f.table, wantTable) {
		t.Fatalf("table = %v", f.table)
	}
	firstSplit, lastBypass := -1, -1
	for i, c := range f.calls {
		if strings.HasPrefix(c, "add 0.0.0.0") && firstSplit < 0 {
			firstSplit = i
		}
		if strings.HasPrefix(c, "add ") && strings.Contains(c, "255.255.255.255") {
			lastBypass = i
		}
	}
	if firstSplit < lastBypass {
		t.Fatalf("split routes added before bypass routes: %v", f.calls)
	}
	if !reflect.DeepEqual(st.Bypass, []string{"198.51.100.10", "203.0.113.20"}) || st.Since != "2026-10-23 20:00:00" {
		t.Fatalf("state = %+v", st)
	}
}

func TestApplyUpdatesBypassOnlyAndKeepsSince(t *testing.T) {
	f := newFake()
	st, _ := Apply(f.run, nil, want(), "t1")
	w := want()
	w.Bypass = []string{"203.0.113.20", "8.8.8.8"}
	f.calls = nil
	st, err := Apply(f.run, st, w, "t2")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "128.0.0.0") {
			t.Fatalf("split routes touched on bypass refresh: %v", f.calls)
		}
	}
	if _, ok := f.table["198.51.100.10/255.255.255.255"]; ok {
		t.Fatal("stale bypass not removed")
	}
	if f.table["8.8.8.8/255.255.255.255"] != "192.168.1.1" || st.Since != "t1" {
		t.Fatalf("table=%v since=%s", f.table, st.Since)
	}
}

func TestApplySwitchExitClearsOldRoutes(t *testing.T) {
	f := newFake()
	st, _ := Apply(f.run, nil, want(), "t1")
	w := want()
	w.Gateway = "192.168.42.128"
	st, err := Apply(f.run, st, w, "t2")
	if err != nil {
		t.Fatal(err)
	}
	if f.table["0.0.0.0/128.0.0.0"] != "192.168.42.128" || st.Since != "t2" {
		t.Fatalf("table=%v", f.table)
	}
	if err := Clear(f.run, st); err != nil {
		t.Fatal(err)
	}
	if len(f.table) != 0 {
		t.Fatalf("routes left after clear: %v", f.table)
	}
}

func TestApplyFailureRollsBack(t *testing.T) {
	f := newFake()
	f.fail = "128.0.0.0"
	st, err := Apply(f.run, nil, want(), "t1")
	if err == nil || st != nil {
		t.Fatalf("expected failure, got %v %v", st, err)
	}
	if len(f.table) != 0 {
		t.Fatalf("partial routes left: %v", f.table)
	}
}

func TestApplyRejectsMissingGateway(t *testing.T) {
	w := want()
	w.OrigGateway = ""
	if _, err := Apply(newFake().run, nil, w, "t"); err == nil {
		t.Fatal("missing original gateway accepted")
	}
}

func TestClearToleratesAlreadyGone(t *testing.T) {
	if err := Clear(newFake().run, &State{Want: want()}); err != nil {
		t.Fatal(err)
	}
}

func TestParseRoutePrint(t *testing.T) {
	out := `===========================================================================
活动路由:
网络目标        网络掩码          网关       接口   跃点数
          0.0.0.0          0.0.0.0      192.168.1.1    192.168.1.100     35
          0.0.0.0          0.0.0.0         在链路上    192.168.42.17   9999
          0.0.0.0          0.0.0.0       10.0.0.1         10.0.0.5     25
===========================================================================
永久路由:
  网络地址          网络掩码  网关地址  跃点数
          0.0.0.0          0.0.0.0      192.168.9.1  默认
`
	got := ParseRoutePrint(out)
	if len(got) != 2 || got[0].Gateway != "10.0.0.1" || got[1].IfaceIP != "192.168.1.100" {
		t.Fatalf("got %+v", got)
	}
}

func TestParseNetworksAndPeers(t *testing.T) {
	nets := ParseNetworks("200 listnetworks <nwid> <name> <mac> <status> <type> <dev> <ZT assigned ips>\n" +
		"200 listnetworks 1111111111000001 品茗 网络锁 02:00:00:00:00:03 OK PRIVATE ethernet_32777 192.168.42.17/24\r\n" +
		"200 listnetworks 1111111111000002 远程打印 02:00:00:00:00:04 OK PRIVATE ethernet_32778 192.168.43.17/24\n")
	if !reflect.DeepEqual(nets, []string{"1111111111000001", "1111111111000002"}) {
		t.Fatalf("nets = %v", nets)
	}
	peers := ParsePeers(`[{"address":"1111111111","role":"LEAF","paths":[{"address":"203.0.113.20/9993"},{"address":"10.1.20.14/9993"}]},
		{"address":"5555555555","role":"PLANET","paths":[{"address":"198.51.100.20/9993"},{"address":"2001:db8::12/9993"}]},
		{"address":"3333333333","role":"LEAF","paths":[{"address":"100.64.3.2/29077"},{"address":"203.0.113.20/9993"}]}]`)
	if !reflect.DeepEqual(peers, []string{"198.51.100.20", "203.0.113.20"}) {
		t.Fatalf("peers = %v", peers)
	}
	if ParsePeers("zerotier-cli: missing authentication token") != nil {
		t.Fatal("garbage parsed as peers")
	}
}

func TestIsPublicIPv4(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "203.0.113.20": true, "192.168.1.1": false, "10.1.2.3": false,
		"172.16.0.1": false, "100.64.0.1": false, "169.254.1.1": false, "224.0.0.1": false, "fe80::1": false, "": false} {
		if IsPublicIPv4(ip) != want {
			t.Errorf("IsPublicIPv4(%q) != %v", ip, want)
		}
	}
}

func TestMissingDetectsClearedRoutes(t *testing.T) {
	st := &State{Want: want()}
	st.Bypass = []string{"198.51.100.10", "203.0.113.20"}
	full := `IPv4 路由表
活动路由:
网络目标        网络掩码          网关       接口   跃点数
          0.0.0.0          0.0.0.0      192.168.1.1    192.168.1.100     35
          0.0.0.0        128.0.0.0   192.168.42.62  192.168.42.103      6
        128.0.0.0        128.0.0.0   192.168.42.62  192.168.42.103      6
    203.0.113.20  255.255.255.255      192.168.1.1    192.168.1.100     36
   198.51.100.10  255.255.255.255      192.168.1.1    192.168.1.100     36
永久路由:
  无
`
	if Missing(full, st) {
		t.Fatal("all routes present but reported missing")
	}
	// 网卡重置后 ZeroTier 网卡上的两条半默认路由没了
	cleared := strings.ReplaceAll(strings.ReplaceAll(full, "          0.0.0.0        128.0.0.0   192.168.42.62  192.168.42.103      6\n", ""), "        128.0.0.0        128.0.0.0   192.168.42.62  192.168.42.103      6\n", "")
	if !Missing(cleared, st) {
		t.Fatal("cleared split routes not detected")
	}
	if !Missing(strings.Replace(full, "   198.51.100.10  255.255.255.255      192.168.1.1    192.168.1.100     36\n", "", 1), st) {
		t.Fatal("missing bypass route not detected")
	}
	if Missing("", st) || Missing(full, nil) {
		t.Fatal("unknown route table must not count as missing")
	}
	if !HasRoute(full, "0.0.0.0", "0.0.0.0", "192.168.1.1") || HasRoute(full, "0.0.0.0", "0.0.0.0", "192.168.42.62") {
		t.Fatal("HasRoute wrong")
	}
}
