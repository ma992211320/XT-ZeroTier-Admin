// Package monitor 「日志占用」视图：解析拷到本机的锁主机服务日志
// log_YYYYMMDD.log，按软件/机器聚合在线情况（对应 PinmingLockMonitor.ps1
// 的「在线使用」页签）。
package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/gbk"
	"pinming-remote/internal/lockhost"
	"pinming-remote/internal/session"
	"pinming-remote/internal/softmap"
)

// Node 树节点（前端渲染用）。
type Node struct {
	Text     string `json:"text"`
	Kind     string `json:"kind"` // ok / warn / info
	Children []Node `json:"children,omitempty"`
}

// Result 一次日志聚合结果。
type Result struct {
	Ok     bool   `json:"ok"`
	Status string `json:"status"`
	Nodes  []Node `json:"nodes"`
}

// Analyze 解析路径（log 文件或所在目录），按视图聚合。
// bySoft=true 按软件分组，否则按机器；windowMinutes 在线窗口；
// onlineOnly=true 只显示窗口内的记录。
func Analyze(path string, bySoft bool, windowMinutes int, onlineOnly bool) Result {
	events, files := readEvents(path)
	if len(events) == 0 {
		return Result{
			Ok: false,
			Status: "未解析到任何 申请Token 记录。请确认日志路径正确（文件 log_YYYYMMDD.log 或其所在目录）。已扫描: " +
				strings.Join(files, ", "),
		}
	}

	latest, earliest := events[0].Time, events[0].Time
	for _, e := range events {
		if e.Time.After(latest) {
			latest = e.Time
		}
		if e.Time.Before(earliest) {
			earliest = e.Time
		}
	}
	if windowMinutes <= 0 {
		windowMinutes = 30
	}
	threshold := latest.Add(-time.Duration(windowMinutes) * time.Minute)

	use := events
	if onlineOnly {
		use = nil
		for _, e := range events {
			if !e.Time.Before(threshold) {
				use = append(use, e)
			}
		}
	}

	onlineMachines := map[string]bool{}
	onlineSofts := map[string]bool{}
	for _, e := range events {
		if !e.Time.Before(threshold) {
			onlineMachines[e.Machine] = true
			onlineSofts[e.SoftID] = true
		}
	}

	var nodes []Node
	if bySoft {
		nodes = groupBySoft(use, threshold, onlineSofts)
	} else {
		nodes = groupByMachine(use, threshold)
	}

	allMachines := map[string]bool{}
	allSofts := map[string]bool{}
	for _, e := range events {
		allMachines[e.Machine] = true
		allSofts[e.SoftID] = true
	}
	status := fmt.Sprintf("日志范围 %s ~ %s  |  在线窗口 %d 分钟内: 节点 %d 台 / 软件 %d 个  |  全天累计: 节点 %d 台 / 软件 %d 个 / 记录 %d 条",
		earliest.Format("01-02 15:04"), latest.Format("01-02 15:04"), windowMinutes,
		len(onlineMachines), len(onlineSofts), len(allMachines), len(allSofts), len(events))

	return Result{Ok: true, Status: status, Nodes: nodes}
}

// readEvents 读取路径下的申请Token事件（只取 token 行，与 PS 监控页一致）。
func readEvents(path string) (events []session.Event, files []string) {
	var paths []string
	st, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, nil
	case st.IsDir():
		entries, _ := os.ReadDir(path)
		type ff struct {
			p   string
			mod time.Time
		}
		var list []ff
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if ok, _ := filepath.Match("log_*.log", e.Name()); !ok {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			list = append(list, ff{filepath.Join(path, e.Name()), info.ModTime()})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].mod.Before(list[j].mod) })
		for _, f := range list {
			paths = append(paths, f.p)
		}
	default:
		paths = []string{path}
	}

	for _, p := range paths {
		files = append(files, filepath.Base(p))
		text, err := gbk.ReadFile(p)
		if err != nil {
			continue
		}
		evs, _, _, _ := lockhost.ParseServiceLogText(text)
		for _, e := range evs {
			if e.Type == session.EventToken {
				events = append(events, e)
			}
		}
	}
	return events, files
}

func groupBySoft(events []session.Event, threshold time.Time, onlineSofts map[string]bool) []Node {
	type mstat struct {
		last     time.Time
		count    int
		sessions map[string]bool
	}
	bySoft := map[string]map[string]*mstat{}
	counts := map[string]int{}
	for _, e := range events {
		machines, ok := bySoft[e.SoftID]
		if !ok {
			machines = map[string]*mstat{}
			bySoft[e.SoftID] = machines
		}
		m, ok := machines[e.Machine]
		if !ok {
			m = &mstat{sessions: map[string]bool{}}
			machines[e.Machine] = m
		}
		if e.Time.After(m.last) {
			m.last = e.Time
		}
		m.count++
		if e.Pss != "" {
			m.sessions[e.Pss] = true
		}
		counts[e.SoftID]++
	}

	sids := sortedNumeric(keysOf(bySoft))
	var nodes []Node
	for _, sid := range sids {
		machines := bySoft[sid]
		mark, kind := "○", "info"
		if onlineSofts[sid] {
			mark, kind = "●", "ok"
		}
		root := Node{
			Text: fmt.Sprintf("%s [%s] %s  — 节点数 %d，记录 %d", mark, sid, softmap.Name(sid), len(machines), counts[sid]),
			Kind: kind,
		}
		for _, mn := range sortedKeys(machines) {
			m := machines[mn]
			flag := "离线"
			if !m.last.Before(threshold) {
				flag = "在线"
			}
			root.Children = append(root.Children, Node{
				Text: fmt.Sprintf("%s   最后活跃 %s  [%s]  会话数 %d  记录 %d",
					mn, m.last.Format("01-02 15:04:05"), flag, len(m.sessions), m.count),
				Kind: "info",
			})
		}
		nodes = append(nodes, root)
	}
	return nodes
}

func groupByMachine(events []session.Event, threshold time.Time) []Node {
	type sstat struct {
		last  time.Time
		count int
	}
	byMachine := map[string]map[string]*sstat{}
	counts := map[string]int{}
	lastOf := map[string]time.Time{}
	for _, e := range events {
		softs, ok := byMachine[e.Machine]
		if !ok {
			softs = map[string]*sstat{}
			byMachine[e.Machine] = softs
		}
		s, ok := softs[e.SoftID]
		if !ok {
			s = &sstat{}
			softs[e.SoftID] = s
		}
		if e.Time.After(s.last) {
			s.last = e.Time
		}
		s.count++
		counts[e.Machine]++
		if e.Time.After(lastOf[e.Machine]) {
			lastOf[e.Machine] = e.Time
		}
	}

	var nodes []Node
	for _, mn := range sortedKeys(byMachine) {
		softs := byMachine[mn]
		last := lastOf[mn]
		mark, flag, kind := "○", "离线", "info"
		if !last.Before(threshold) {
			mark, flag, kind = "●", "在线", "ok"
		}
		root := Node{
			Text: fmt.Sprintf("%s %s   [%s]  软件数 %d  记录 %d  最后活跃 %s",
				mark, mn, flag, len(softs), counts[mn], last.Format("01-02 15:04:05")),
			Kind: kind,
		}
		for _, sid := range sortedNumeric(keysOf(softs)) {
			s := softs[sid]
			root.Children = append(root.Children, Node{
				Text: fmt.Sprintf("[%s] %s   最后 %s  记录 %d",
					sid, softmap.Name(sid), s.last.Format("01-02 15:04:05"), s.count),
				Kind: "info",
			})
		}
		nodes = append(nodes, root)
	}
	return nodes
}

func sortedNumeric(keys []string) []string {
	sort.Slice(keys, func(i, j int) bool {
		a, _ := strconv.Atoi(keys[i])
		b, _ := strconv.Atoi(keys[j])
		return a < b
	})
	return keys
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := keysOf(m)
	sort.Strings(out)
	return out
}
