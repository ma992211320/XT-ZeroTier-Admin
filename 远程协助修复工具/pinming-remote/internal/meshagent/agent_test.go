package meshagent

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"pinming-remote/internal/meshrule"
)

type fakePlatform struct {
	token   string
	node    string
	nets    []string
	pingOK  []bool // 依次返回，用完后一直返回最后一个
	rules   meshrule.Settings
	global  *GlobalState
	core    bool
	coreRun int // StartCore 被调用次数
	stops   int
	status  Status
	logs    []string
	ran     []string
	down    map[string]bool // 设了就按地址决定通不通（测主备线路）
}

func (f *fakePlatform) Token() string                 { return f.token }
func (f *fakePlatform) ZeroTier() (string, []string)  { return f.node, f.nets }
func (f *fakePlatform) LocalRules() meshrule.Settings { return f.rules }
func (f *fakePlatform) GlobalActive() bool            { return f.global != nil }
func (f *fakePlatform) CoreRunning() bool             { return f.core }
func (f *fakePlatform) CoreWarning() string           { return "" }
func (f *fakePlatform) WriteStatus(s Status)          { f.status = s }
func (f *fakePlatform) Log(msg string)                { f.logs = append(f.logs, msg) }
func (f *fakePlatform) Host() string                  { return "VM-EXAMPLE-ubuntu" }
func (f *fakePlatform) RunCommand(typ string) (string, error) {
	f.ran = append(f.ran, typ)
	if typ == "update" {
		return "", errors.New("下载失败")
	}
	return typ + " 的结果", nil
}
func (f *fakePlatform) StartCore(Route, meshrule.Settings) error {
	f.core = true
	f.coreRun++
	return nil
}
func (f *fakePlatform) StopCore() {
	if f.core {
		f.stops++
	}
	f.core = false
}
func (f *fakePlatform) Ping(ip string) bool {
	if f.down != nil {
		return !f.down[ip]
	}
	ok := f.pingOK[0]
	if len(f.pingOK) > 1 {
		f.pingOK = f.pingOK[1:]
	}
	return ok
}
func (f *fakePlatform) SetGlobal(r *Route, now string) (*GlobalState, error) {
	if r == nil {
		f.global = nil
		return nil, nil
	}
	if f.global == nil || f.global.Gateway != r.Gateway {
		f.global = &GlobalState{NetworkID: r.NetworkID, Label: r.Label, Gateway: r.Gateway, Since: now}
	}
	return f.global, nil
}

type fakeAPI struct {
	routes   []Route
	err      error
	reports  []string
	commands []Command
	extra    url.Values
	results  []string
}

func (f *fakeAPI) FetchConfig(_, _ string, _ []string, extra url.Values) (Config, error) {
	f.extra = extra
	cmds := f.commands
	f.commands = nil // 领走一次
	return Config{Routes: f.routes, Commands: cmds}, f.err
}
func (f *fakeAPI) CommandResult(_, _ string, id int, ok bool, out string) error {
	f.results = append(f.results, map[bool]string{true: "ok", false: "fail"}[ok]+"|"+out)
	return nil
}
func (f *fakeAPI) Report(_, _, nwid string, ok bool, msg string) error {
	f.reports = append(f.reports, nwid+"|"+map[bool]string{true: "ok", false: "fail"}[ok]+"|"+msg)
	return nil
}

const nw = "1111111111000001"

func setup(mode string, pings ...bool) (*Agent, *fakePlatform, *fakeAPI) {
	p := &fakePlatform{token: "t", node: "3333333333", nets: []string{nw}, pingOK: pings, rules: meshrule.Settings{Mode: mode}}
	api := &fakeAPI{routes: []Route{{NetworkID: nw, ExitID: 5, Label: "首尔", Gateway: "192.168.42.243"}}}
	clock := time.Date(2026, 10, 24, 20, 0, 0, 0, time.Local)
	a := &Agent{P: p, API: api, Now: func() time.Time { clock = clock.Add(Interval); return clock }}
	return a, p, api
}

func TestGlobalModeAppliesAndReports(t *testing.T) {
	a, p, api := setup(meshrule.ModeGlobal, true)
	a.Once()
	if p.global == nil || p.core || !p.status.Active || p.status.Mode != "global" || p.status.Label != "首尔" {
		t.Fatalf("global not applied: %+v status=%+v", p.global, p.status)
	}
	if len(api.reports) != 1 || api.reports[0] != nw+"|ok|" {
		t.Fatalf("reports = %v", api.reports)
	}
	a.Once()
	if len(api.reports) != 1 {
		t.Fatal("unchanged state reported again within the interval")
	}
}

// 1.1.4 修的问题：分流内核已在运行时，丢一个 ping 不能停内核，连续 3 次才停。
func TestSmartModeToleratesLostPings(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true, false, false, true, false, false, false)
	a.Once() // 启动
	if !p.core || p.coreRun != 1 {
		t.Fatal("core not started")
	}
	a.Once() // 丢 1 次
	a.Once() // 丢 2 次
	if !p.core || p.stops != 0 {
		t.Fatal("core stopped before 3 consecutive failures")
	}
	a.Once() // 通了，计数清零
	a.Once()
	a.Once()
	if !p.core {
		t.Fatal("core stopped after only 2 failures following a success")
	}
	a.Once() // 连续第 3 次
	if p.core || p.stops != 1 {
		t.Fatal("core not stopped after 3 consecutive failures")
	}
	if !strings.Contains(p.logs[len(p.logs)-1], "连续 3 次 ping 不通") {
		t.Fatalf("stop reason not logged: %v", p.logs)
	}
	if last := api.reports[len(api.reports)-1]; !strings.HasPrefix(last, nw+"|fail|出口「首尔」连不上") {
		t.Fatalf("failure not reported: %v", api.reports)
	}
}

func TestDoesNotStartWhenExitUnreachable(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, false)
	a.Once()
	if p.core || p.global != nil || p.status.Active {
		t.Fatal("started although the exit did not answer")
	}
	if len(p.logs) != 0 {
		t.Fatalf("nothing was active, should not log a stop: %v", p.logs)
	}
	if len(api.reports) != 1 || !strings.Contains(api.reports[0], "连不上") {
		t.Fatalf("reports = %v", api.reports)
	}
}

func TestZeroTierHiccupKeepsExit(t *testing.T) {
	a, p, _ := setup(meshrule.ModeSmart, true)
	a.Once()
	p.node, p.nets = "", nil // zerotier-cli 一次没查到
	a.Once()
	if !p.core {
		t.Fatal("core stopped on a single empty zerotier-cli answer")
	}
	for i := 0; i < 3; i++ {
		a.Once()
	}
	if p.core {
		t.Fatal("core kept running after zerotier stayed unavailable")
	}
	if !strings.Contains(strings.Join(p.logs, "\n"), "不再走出口") {
		t.Fatalf("stop reason not logged: %v", p.logs)
	}
}

func TestServerModeOverridesLocal(t *testing.T) {
	a, p, api := setup(meshrule.ModeGlobal, true)
	api.routes[0].Mode = meshrule.ModeSmart
	a.Once()
	if !p.core || p.global != nil {
		t.Fatal("website mode not used")
	}
	api.routes[0].Mode = meshrule.ModeGlobal
	a.Once()
	if p.core || p.global == nil {
		t.Fatal("switching to global on the website did not stop the core")
	}
}

func TestLoggedOutOrNoChoiceGoesDirect(t *testing.T) {
	a, p, api := setup(meshrule.ModeGlobal, true)
	a.Once()
	api.routes = nil
	a.Once()
	if p.global != nil || p.status.Active {
		t.Fatal("still on exit after the choice was removed")
	}
	a2, p2, _ := setup(meshrule.ModeGlobal, true)
	p2.token = ""
	a2.Once()
	if p2.global != nil {
		t.Fatal("went through exit without login")
	}
}

func TestOfflineKeepsCachedConfig(t *testing.T) {
	a, p, api := setup(meshrule.ModeGlobal, true)
	a.Once()
	api.err = &APIError{Code: "NETWORK", Message: "连不上服务器"}
	a.Once()
	if p.global == nil {
		t.Fatal("website offline should keep the last choice")
	}
	api.err = &APIError{Code: "TOKEN_INVALID", Message: "未登录"}
	a.Once()
	if p.global != nil {
		t.Fatal("invalid token should drop the exit")
	}
}

func TestOnlyOneExitAtATime(t *testing.T) {
	a, p, api := setup(meshrule.ModeGlobal, true)
	p.nets = append(p.nets, "1111111111000002")
	api.routes = append(api.routes, Route{NetworkID: "1111111111000002", ExitID: 6, Label: "首尔2", Gateway: "192.168.43.243"})
	a.Once()
	if p.global == nil || p.global.Gateway != "192.168.42.243" {
		t.Fatalf("first route not used: %+v", p.global)
	}
	if !strings.Contains(strings.Join(api.reports, "\n"), "1111111111000002|fail|本机已走「首尔」出口") {
		t.Fatalf("second network not told: %v", api.reports)
	}
}

// 同一台出口在两个网络里：主线路断了改走备用线路，恢复后切回；都断时先保持当前线路，3 次后才直连
func TestFallbackLine(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true)
	backup := "1111111111000002"
	p.nets = append(p.nets, backup)
	api.routes[0].ExitMember = "4444444444"
	api.routes = append(api.routes, Route{NetworkID: backup, ExitID: 6, ExitMember: "4444444444", Label: "首尔", Gateway: "192.168.43.243", Fallback: true})
	p.down = map[string]bool{}
	a.Once()
	if p.status.Gateway != "192.168.42.243" || strings.Contains(strings.Join(api.reports, "\n"), "只能走一个出口") {
		t.Fatalf("primary not used or fallback reported as conflict: %+v %v", p.status, api.reports)
	}
	p.down["192.168.42.243"] = true
	a.Once()
	if !p.core || p.status.Gateway != "192.168.43.243" || api.reports[len(api.reports)-1] != backup+"|ok|" {
		t.Fatalf("did not switch to fallback: %+v %v", p.status, api.reports)
	}
	p.down["192.168.43.243"] = true
	a.Once()
	a.Once()
	if !p.core || p.status.Gateway != "192.168.43.243" {
		t.Fatalf("both down briefly: should keep current line: %+v", p.status)
	}
	a.Once()
	if p.core || p.status.Active {
		t.Fatal("should go direct after 3 rounds with no line")
	}
	p.down = map[string]bool{}
	a.Once()
	if !p.core || p.status.Gateway != "192.168.42.243" {
		t.Fatalf("did not return to primary: %+v", p.status)
	}
}

// 网站后台的远程指令：本轮切换完再执行，逐条回报；apply 回报刚生效的状态
func TestRemoteCommands(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true)
	a.Once()
	api.commands = []Command{{ID: 1, Type: "apply"}, {ID: 2, Type: "test"}, {ID: 3, Type: "update"}}
	a.Once()
	if strings.Join(p.ran, ",") != "test,update" {
		t.Fatalf("ran %v", p.ran)
	}
	if len(api.results) != 3 || !strings.HasPrefix(api.results[0], "ok|已重新检查：走出口「首尔」") ||
		api.results[1] != "ok|test 的结果" || !strings.HasPrefix(api.results[2], "fail|下载失败") {
		t.Fatalf("results %v", api.results)
	}
	a.Once()
	if len(api.results) != 3 {
		t.Fatal("commands ran twice")
	}
}

// 拉配置时带上主机名、支持指令的标记和上一轮的状态，网站后台才能列出设备
func TestDeviceInfoSentWithConfig(t *testing.T) {
	a, _, api := setup(meshrule.ModeGlobal, true)
	a.Once()
	if api.extra.Get("cmd") != "1" || api.extra.Get("host") != "VM-EXAMPLE-ubuntu" || api.extra.Get("status") != "" {
		t.Fatalf("first fetch extra = %v", api.extra)
	}
	a.Once()
	if !strings.Contains(api.extra.Get("status"), `"label":"首尔"`) {
		t.Fatalf("status not sent: %v", api.extra)
	}
}
