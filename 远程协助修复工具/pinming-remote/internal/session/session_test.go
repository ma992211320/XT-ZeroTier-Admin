package session

// 对拍 tools\test-onlinemodel.ps1 的 5 个场景（PS Agent v1.4.11 行为基准）。

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 8, 28, 12, 0, 0, 0, time.Local)

func ev(typ, sid, hw, pss, mach string, minAgo int) Event {
	return Event{
		Time:    t0.Add(-time.Duration(minAgo) * time.Minute),
		Type:    typ,
		SoftID:  sid,
		Hwid:    hw,
		Pss:     pss,
		Machine: mach,
	}
}

// 事件：A 机开了 261(70分钟前) 和 19(60分钟前)；B 机开了 19(50分钟前)；
// C 机开了 1(5分钟前)；另有一条“现在”的锚点事件（C 机 1 号软件再次申请）。
func baseEvents() []Event {
	return []Event{
		ev(EventToken, "261", "aaa1", "pss_1", "MACH-A", 70),
		ev(EventToken, "19", "aaa1", "pss_2", "MACH-A", 60),
		ev(EventToken, "19", "bbb2", "pss_3", "MACH-B", 50),
		ev(EventToken, "1", "ccc3", "pss_4", "MACH-C", 5),
		ev(EventToken, "1", "ccc3", "pss_4", "MACH-C", 0),
	}
}

func online(g map[string]map[string]time.Time, sid, machine string) bool {
	m, ok := g[sid]
	if !ok {
		return false
	}
	_, ok = m[machine]
	return ok
}

// 场景1：A 连2条、C 连1条、B 断开，全部反查到名字。
func TestS1TwoConnsAllResolved(t *testing.T) {
	live := LiveSnapshot{NetstatOk: true, Clients: []LiveConn{
		{IP: "10.0.0.1", Machine: "MACH-A", Conns: 2, Ports: []string{"4000"}},
		{IP: "10.0.0.3", Machine: "MACH-C", Conns: 1, Ports: []string{"4000"}},
	}}
	g := OnlineGroups(baseEvents(), 30, live, t0)
	if !online(g, "261", "MACH-A") || !online(g, "19", "MACH-A") {
		t.Error("A 两条连接: 261+19 都应在线")
	}
	if online(g, "19", "MACH-B") {
		t.Error("B 无连接: 50分钟前登录已超窗，不应在线")
	}
	if !online(g, "1", "MACH-C") {
		t.Error("C 在线: 软件 1 应含 MACH-C")
	}
}

// 场景2：A 只剩1条连接 → 只算最近登录的 19，261 掉线。
func TestS2SingleConnKeepsNewest(t *testing.T) {
	live := LiveSnapshot{NetstatOk: true, Clients: []LiveConn{
		{IP: "10.0.0.1", Machine: "MACH-A", Conns: 1, Ports: []string{"4000"}},
		{IP: "10.0.0.3", Machine: "MACH-C", Conns: 1, Ports: []string{"4000"}},
	}}
	g := OnlineGroups(baseEvents(), 30, live, t0)
	if !online(g, "19", "MACH-A") {
		t.Error("A 单连接: 19(较新)应在线")
	}
	if online(g, "261", "MACH-A") {
		t.Error("A 单连接: 261(较旧)不应在线")
	}
}

// 场景3：有一条反查不到名字的连接 → 不在名单的机器退窗口判定。
func TestS3UnresolvedConnFallsBackToWindow(t *testing.T) {
	live := LiveSnapshot{NetstatOk: true, Clients: []LiveConn{
		{IP: "10.0.0.1", Machine: "MACH-A", Conns: 2, Ports: []string{"4000"}},
		{IP: "10.0.0.9", Machine: "", Conns: 1, Ports: []string{"4000"}},
	}}
	g := OnlineGroups(baseEvents(), 30, live, t0)
	if !online(g, "1", "MACH-C") {
		t.Error("未识别连接存在: C(5分钟前,窗口内)应在线")
	}
	if online(g, "19", "MACH-B") {
		t.Error("未识别连接存在: B(50分钟前,窗口外)不应在线")
	}
}

// 场景4：netstat 失败 → 全部退窗口判定（老行为）。
func TestS4NetstatFailedWindowOnly(t *testing.T) {
	live := LiveSnapshot{NetstatOk: false}
	g := OnlineGroups(baseEvents(), 30, live, t0)
	if !online(g, "1", "MACH-C") {
		t.Error("无实时数据: C 在窗口内应在线")
	}
	if len(g) != 1 {
		t.Errorf("无实时数据: A/B 窗口外不应在线，got %d 个软件", len(g))
	}
}

// 场景5：netstat 正常但无任何连接 → 不判死刑，退窗口判定（客户端间歇轮询）。
func TestS5EmptySnapshotWindowOnly(t *testing.T) {
	live := LiveSnapshot{NetstatOk: true, Clients: nil}
	g := OnlineGroups(baseEvents(), 30, live, t0)
	if !online(g, "1", "MACH-C") {
		t.Error("快照无连接: C(5分钟前,窗口内)仍应在线")
	}
	if len(g) != 1 {
		t.Errorf("快照无连接: A/B 窗口外不应在线，got %d 个软件", len(g))
	}
}

// 补充：登录后出现 offline 事件 → 会话下线，即便时间在窗口内。
func TestOfflineEventKillsSession(t *testing.T) {
	events := []Event{
		ev(EventToken, "1", "ccc3", "pss_4", "MACH-C", 10),
		ev(EventOffline, "1", "ccc3", "pss_4", "", 3),
		ev(EventToken, "19", "aaa1", "pss_2", "MACH-A", 5),
	}
	g := OnlineGroups(events, 30, LiveSnapshot{NetstatOk: true}, t0)
	if online(g, "1", "MACH-C") {
		t.Error("offline 事件后 C 不应在线")
	}
	if !online(g, "19", "MACH-A") {
		t.Error("A 窗口内应在线")
	}
}

// 补充：机器名缺失时用 硬件ID 前 8 位构造“未知机器(...)”。
func TestDuplicateTokenSameSession(t *testing.T) {
	events := []Event{
		ev(EventToken, "1", "ccc3", "pss_4", "MACH-C", 8),
		ev(EventToken, "1", "ccc3", "pss_4", "MACH-C", 5),
		ev(EventLogin, "1", "ccc3", "pss_4", "", 4),
	}
	g := OnlineGroups(events, 30, LiveSnapshot{}, t0)
	if !online(g, "1", "MACH-C") {
		t.Error("重复 Token/登录应去重后仍在线")
	}
	if len(g["1"]) != 1 {
		t.Errorf("同一 softId|Hwid|Pss 只应算一台，got %d", len(g["1"]))
	}
}

func TestUnknownMachineName(t *testing.T) {
	events := []Event{
		ev(EventLogin, "1", "deadbeefcafe", "pss_9", "", 5),
	}
	g := OnlineGroups(events, 30, LiveSnapshot{}, t0)
	if !online(g, "1", "未知机器(deadbeef)") {
		t.Errorf("应产生 未知机器(deadbeef)，got %v", g)
	}
}
