// Package session 实现在线判定的会话模型（对应 PS Agent v1.4.11 的
// Get-OnlineGroupsFromEvents）。
//
// 以 (softId | 客户端硬件ID | 进程pss) 为一个会话。实时 TCP 连接只作正向
// 证据、不作下线依据（客户端与锁服务是间歇轮询，快照瞬间无连接不代表下线；
// 机器名反查也可能被客户端防火墙拦掉）：
//   - 机器名匹配到实时连接 → 按登录时间取最近 K 个软件会话（K=该机连接数，
//     登录须在 24 小时内）；
//   - 没匹配到（无连接、反查失败、netstat 失败均同）→ 退回窗口判定
//     （登录时间在 windowMinutes 内即算在线）；
//   - 所有情况都要求登录后没出现过“不在线”事件。
//
// 窗口锚点取 max(最新日志事件, 当前时间)：长时间没人登录时旧会话按钟点自然过期。
package session

import (
	"sort"
	"strings"
	"time"
)

// 事件类型，对应服务日志三类行。
const (
	EventToken   = "token"   // TokenController 申请Token（带机器名）
	EventLogin   = "login"   // SessionManager 用户首次登录
	EventOffline = "offline" // SessionManager 用户不在线(Session不存在)
)

// Event 服务日志解析出的一条事件。
type Event struct {
	Time    time.Time
	Type    string
	SoftID  string
	Hwid    string
	Pss     string
	Machine string // 只有 token 行带机器名
}

// LiveConn 一个实时连接来源（按 IP 聚合后的条目）。
type LiveConn struct {
	IP      string
	Machine string // 反查到的机器名，可为空
	Conns   int
	Ports   []string
}

// LiveSnapshot 锁服务端口已建立 TCP 连接的快照。
type LiveSnapshot struct {
	NetstatOk bool // netstat 是否执行成功；false 时全部退窗口判定
	Clients   []LiveConn
}

// OnlineGroups 返回 softId -> (机器名 -> 最近登录时间)。
func OnlineGroups(events []Event, windowMinutes int, live LiveSnapshot, now time.Time) map[string]map[string]time.Time {
	groups := map[string]map[string]time.Time{}
	if len(events) == 0 {
		return groups
	}

	latest := time.Time{}
	for _, e := range events {
		if e.Time.After(latest) {
			latest = e.Time
		}
	}
	anchor := latest
	if now.After(anchor) {
		anchor = now
	}
	if windowMinutes <= 0 {
		windowMinutes = 30
	}
	threshold := anchor.Add(-time.Duration(windowMinutes) * time.Minute)

	// 硬件ID -> 机器名（只有 token 行带机器名，用它给会话补名字）
	hwMachine := map[string]string{}
	for _, e := range events {
		if e.Type == EventToken && e.Machine != "" {
			hwMachine[e.Hwid] = e.Machine
		}
	}

	type sess struct {
		softID  string
		hwid    string
		machine string
		login   time.Time
		offline time.Time
	}
	sessions := map[string]*sess{}
	for _, e := range events {
		if e.SoftID == "" {
			continue
		}
		key := e.SoftID + "|" + e.Hwid + "|" + e.Pss
		s, ok := sessions[key]
		if !ok {
			s = &sess{softID: e.SoftID, hwid: e.Hwid}
			sessions[key] = s
		}
		if e.Machine != "" && s.machine == "" {
			s.machine = e.Machine
		}
		if e.Type == EventOffline {
			if e.Time.After(s.offline) {
				s.offline = e.Time
			}
		} else {
			if e.Time.After(s.login) {
				s.login = e.Time
			}
		}
	}

	// 实时连接：机器名(大写) -> 连接数（同名多 IP 累加）。只作正向证据。
	liveNames := map[string]int{}
	liveOk := live.NetstatOk
	if liveOk {
		for _, c := range live.Clients {
			if c.Machine != "" {
				liveNames[strings.ToUpper(c.Machine)] += c.Conns
			}
		}
	}
	liveThreshold := anchor.Add(-24 * time.Hour)

	// 按机器聚合：机器 -> (softId -> 最近登录时间)。同一软件多次启动只留最新。
	type machineSofts struct {
		machine string
		softs   map[string]time.Time
	}
	byMachine := map[string]*machineSofts{}
	for _, s := range sessions {
		if s.offline.After(s.login) {
			continue // 登录后又被判定不在线 → 已下线
		}
		mach := s.machine
		if mach == "" {
			mach = hwMachine[s.hwid]
		}
		if mach == "" {
			h := s.hwid
			if len(h) > 8 {
				h = h[:8]
			}
			mach = "未知机器(" + h + ")"
		}
		mk := strings.ToUpper(mach)
		ms, ok := byMachine[mk]
		if !ok {
			ms = &machineSofts{machine: mach, softs: map[string]time.Time{}}
			byMachine[mk] = ms
		}
		if cur, ok := ms.softs[s.softID]; !ok || s.login.After(cur) {
			ms.softs[s.softID] = s.login
		}
	}

	for mk, ms := range byMachine {
		// 展开并按登录时间从新到旧排
		type entry struct {
			sid string
			t   time.Time
		}
		entries := make([]entry, 0, len(ms.softs))
		for sid, t := range ms.softs {
			entries = append(entries, entry{sid, t})
		}
		sort.Slice(entries, func(i, j int) bool {
			if !entries[i].t.Equal(entries[j].t) {
				return entries[i].t.After(entries[j].t)
			}
			return entries[i].sid < entries[j].sid
		})

		keepN := 0
		if cap, matched := liveNames[mk]; liveOk && matched {
			// 匹配到实时连接（正向证据）：最多算 K 个软件会话，登录须在 24h 内
			if cap < 1 {
				cap = 1
			}
			for i := 0; i < len(entries) && keepN < cap; i++ {
				if entries[i].t.Before(liveThreshold) {
					break
				}
				keepN++
			}
		} else {
			// 没匹配到连接不等于下线 → 退回窗口判定
			for i := 0; i < len(entries); i++ {
				if !entries[i].t.Before(threshold) {
					keepN++
				} else {
					break
				}
			}
		}

		for i := 0; i < keepN; i++ {
			sid := entries[i].sid
			g, ok := groups[sid]
			if !ok {
				g = map[string]time.Time{}
				groups[sid] = g
			}
			if cur, ok := g[ms.machine]; !ok || entries[i].t.After(cur) {
				g[ms.machine] = entries[i].t
			}
		}
	}
	return groups
}
