package meshagent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"pinming-remote/internal/meshrule"
)

const (
	// Interval 两轮检查的间隔。
	Interval = 30 * time.Second
	// MaxFails 出口连续这么多次 ping 不通就恢复直连。
	MaxFails = 3
	// ReportInterval 状态没变也隔这么久回报一次。
	ReportInterval  = 10 * time.Minute
	ModeExitPending = "exit-pending"
)

// ErrExitPending means the platform is keeping a protected core alive while
// waiting for the selected exit to start forwarding traffic.
var ErrExitPending = errors.New("正在验证出口转发与加密 DNS，DNS 防护保持开启")

// Status 后台写给界面 / 命令行看的本机出口状态（JSON 字段与 Windows 版 status.json 一致）。
type Status struct {
	Active             bool   `json:"active"`
	Direct             bool   `json:"direct,omitempty"`
	Protected          bool   `json:"protected,omitempty"`
	Mode               string `json:"mode"` // global / smart / list
	NetworkID          string `json:"networkId"`
	Label              string `json:"label"`
	Gateway            string `json:"gateway"`
	RegionalDNSAddress string `json:"regionalDNSAddress,omitempty"`
	RegionalDNSPort    uint16 `json:"regionalDNSPort,omitempty"`
	Since              string `json:"since"`
	Error              string `json:"error"`
	UpdatedAt          string `json:"updatedAt"`
}

// GlobalState 全局模式下已加好的出口路由。
type GlobalState struct {
	NetworkID string
	Label     string
	Gateway   string
	Since     string
}

// Platform 和系统相关的操作。
type Platform interface {
	Token() string
	// ZeroTier 本机节点和已加入的网络；查不到返回空。
	ZeroTier() (node string, networks []string)
	// Ping 出口通不通（实现里应发多个包，有一个回来就算通）。
	Ping(ip string) bool
	// LocalRules 本机保存的分流方式；网站上没设时用它。
	LocalRules() meshrule.Settings

	// SetGlobal 全局模式：r 非空就让全部外网流量走这个出口，为空就撤掉。
	// 返回当前已生效的状态（撤掉或失败后为 nil）。
	SetGlobal(r *Route, now string) (*GlobalState, error)
	GlobalActive() bool

	// StartCore 智能分流 / 指定网站：按规则运行分流内核（已在运行且配置没变时什么都不做）。
	StartCore(r Route, rules meshrule.Settings) error
	StopCore()
	CoreRunning() bool
	// CoreWarning 分流已运行但有隐患时的提示（如别的代理软件也开着虚拟网卡），没有返回空。
	CoreWarning() string

	WriteStatus(Status)
	Log(msg string)

	// Host 主机名，显示在网站后台的设备清单里。
	Host() string
	// RunCommand 执行网站后台发来的远程指令（test 解锁测试 / log 取日志 / update 检查更新 / uninstall 卸载），返回给后台看的文字。
	RunCommand(typ string) (string, error)
}

// API Agent 用到的网站接口（Client 实现，测试里可替换）。
type API interface {
	FetchConfig(token, node string, networks []string, extra url.Values) (Config, error)
	Report(token, node, networkID string, ok bool, message string) error
	CommandResult(token, node string, id int, ok bool, output string) error
}

// Agent 后台的一轮轮检查。
type Agent struct {
	P       Platform
	API     API
	Now     func() time.Time
	Latency *LatencyReporter

	fallbackCache    RouteCache
	lastWarmAttempt  time.Time
	cached           []Route // 连不上网站时沿用上次的配置
	fails            int
	lastReport       string
	reportedAt       time.Time
	ztNode           string // 上次查到的本机节点和已加入网络
	ztNets           []string
	ztMiss           int
	coreSince        string
	coreGW           string
	last             *Status // 上一轮写出的状态，下一轮拉配置时带给网站后台
	pendingLine      Route
	pendingSince     time.Time
	forwardingBackup string
	primaryLine      Route
}

func (a *Agent) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Agent) stamp() string { return a.now().Format("2006-01-02 15:04:05") }

// Active 现在是否在走出口（全局路由或分流内核）。
func (a *Agent) Active() bool { return a.P.GlobalActive() || a.P.CoreRunning() }

// Once 做一轮检查。
func (a *Agent) Once() {
	a.once(nil)
}

// PollOnly keeps diagnostics and remote management online while the platform
// has paused route changes for protection recovery or another network owner.
func (a *Agent) PollOnly(status Status) {
	a.once(&status)
}

func (a *Agent) once(observed *Status) {
	token := a.P.Token()
	if previous := a.fallbackCache.TokenHash; previous != "" && previous != routeTokenHash(token) {
		a.cached = nil
		a.fallbackCache = RouteCache{}
		if a.Latency != nil {
			a.Latency.Configure("", "", nil, nil, 0)
		}
	}
	node := ""
	var nets []string
	if token != "" {
		node, nets = a.P.ZeroTier()
		// zerotier-cli 偶尔超时或返回空：沿用上次的结果，连续 3 次查不到才当真，免得误停出口
		if (node == "" || len(nets) == 0) && a.ztNode != "" && a.ztMiss < 3 {
			a.ztMiss++
			node, nets = a.ztNode, a.ztNets
		} else {
			a.ztMiss = 0
			a.ztNode, a.ztNets = node, nets
		}
	}
	var commands []Command
	var fetchErr error
	confirmedDirect := false
	if token == "" || node == "" {
		a.cached = nil
		a.fallbackCache = RouteCache{}
		if store, ok := a.P.(routeStore); ok {
			store.ClearRouteCache()
		}
		if a.Latency != nil {
			a.Latency.Configure("", "", nil, nil, 0)
		}
	} else if cfg, err := a.API.FetchConfig(token, node, nets, a.deviceInfo(observed)); err == nil {
		a.cached = cfg.Routes
		confirmedDirect = len(nets) > 0 && len(cfg.Routes) == 0
		for _, network := range cfg.Networks {
			if network.ChosenExitID > 0 {
				confirmedDirect = false
				break
			}
		}
		a.rememberRoutes(token, node, nets, cfg.Routes)
		commands = cfg.Commands
		if a.Latency != nil {
			a.Latency.Configure(token, node, nets, cfg.Networks, cfg.LatencyWatchSeconds)
		}
	} else if IsCode(err, "TOKEN_INVALID") {
		a.cached = nil
		a.fallbackCache = RouteCache{}
		if store, ok := a.P.(routeStore); ok {
			store.ClearRouteCache()
		}
		if a.Latency != nil {
			a.Latency.Configure("", "", nil, nil, 0)
		}
	} else {
		fetchErr = err
		if len(a.cached) == 0 {
			if store, ok := a.P.(routeStore); ok {
				cache, e := store.LoadRouteCache()
				if e == nil && cache.Matches(token, node, nets, a.now()) {
					a.cached = cache.Routes
					a.fallbackCache = cache
				}
			}
		}
	}
	// 后台的远程指令放在这一轮切换完之后执行：「立即检查」回报的就是刚生效的状态
	if len(commands) > 0 {
		defer a.runCommands(token, node, commands, observed)
	}
	if observed != nil {
		return
	}

	// 一台设备同一时间只走一个出口：第一条是主线路，同一台出口在别的网络里的地址是备用线路
	var target *Route
	var lines []Route
	for i := range a.cached {
		r := a.cached[i]
		if !contains(nets, r.NetworkID) {
			continue
		}
		if target == nil {
			target = &r
			lines = append(lines, r)
			continue
		}
		if r.Fallback && r.ExitMember == target.ExitMember {
			lines = append(lines, r)
			continue
		}
		a.report(token, node, r.NetworkID, r.ExitID, false, "本机已走「"+target.Label+"」出口，同一时间只能走一个出口")
	}

	if target == nil {
		a.fails = 0
		a.primaryLine = Route{}
		a.forwardingBackup = ""
		a.pendingSince = time.Time{}
		if a.Active() {
			a.P.Log("不再走出口（没选出口、已退出登录或本机不在该网络），恢复直连")
		}
		a.stopCore()
		message := ""
		if len(a.P.LocalRules().Applications) > 0 {
			message = "尚未选择可用出口，应用保护保持阻断"
		} else if a.P.LocalRules().DNSProtection {
			message = "尚未选择可用出口，DNS 防护保持阻断"
		}
		if fetchErr != nil {
			message = "无法取得出口配置：" + fetchErr.Error() + "；尚未启用 XT 出口。" + message
		}
		a.setGlobalState(nil, message, confirmedDirect)
		return
	}
	if !sameLine(a.primaryLine, *target) {
		a.primaryLine = *target
		a.forwardingBackup = ""
		a.pendingSince = time.Time{}
	}
	if t, ok := a.pickLine(lines, a.forwardingBackup); ok {
		if t.Gateway != a.forwardingBackup {
			a.forwardingBackup = ""
		}
		target = t
		a.fails = 0
	} else {
		a.fails++
		// 几条线路都暂时不通：已在走出口时先保持当前线路，不在主备之间来回切
		for i := range lines {
			if a.last != nil && a.last.Active && lines[i].Gateway == a.last.Gateway {
				target = &lines[i]
			}
		}
	}
	// 已经在走出口时，连续 3 次不通才放弃；还没走时一次不通就先不切过去。
	active := a.Active()
	if a.fails >= MaxFails || (!active && a.fails > 0) {
		msg := "出口「" + target.Label + "」连不上"
		if len(a.rulesFor(*target).Applications) > 0 {
			a.stopCore()
			a.setGlobal(nil, msg+"，应用保护保持阻断，等待出口恢复")
			a.report(token, node, target.NetworkID, target.ExitID, false, msg)
			return
		}
		if a.P.LocalRules().DNSProtection {
			msg += "，DNS 防护保持阻断，等待出口恢复"
		} else if active {
			msg += "，已自动恢复直连"
			a.P.Log(fmt.Sprintf("%s（连续 %d 次 ping 不通）", msg, a.fails))
		}
		a.stopCore()
		a.setGlobal(nil, msg)
		a.report(token, node, target.NetworkID, target.ExitID, false, msg)
		return
	}
	if rules := a.rulesFor(*target); rules.Mode != meshrule.ModeGlobal {
		err := a.applyCore(*target, rules)
		if err != nil && a.tryBackup(*target, err) && len(lines) > 1 {
			if backup, ok := a.pickLine(lines[1:], ""); ok {
				a.P.Log(fmt.Sprintf("出口「%s」主线路转发或 DNS 未就绪，验证备用线路 %s", target.Label, backup.Gateway))
				a.forwardingBackup = backup.Gateway
				a.pendingSince = time.Time{}
				target = backup
				err = a.applyCore(*target, a.rulesFor(*target))
			}
		}
		if err != nil {
			if !errors.Is(err, ErrExitPending) {
				a.report(token, node, target.NetworkID, target.ExitID, false, err.Error())
			}
			return
		}
		a.pendingSince = time.Time{}
		a.report(token, node, target.NetworkID, target.ExitID, true, "")
		return
	}
	a.stopCore()
	if err := a.setGlobal(target, ""); err != nil {
		a.report(token, node, target.NetworkID, target.ExitID, false, err.Error())
		return
	}
	a.report(token, node, target.NetworkID, target.ExitID, true, "")
}

func sameLine(a, b Route) bool {
	return a.NetworkID == b.NetworkID && a.ExitID == b.ExitID && a.Gateway == b.Gateway
}

// A brief grace period lets the server apply new forwarding permissions.
// Once on a validated backup, keep it until it fails or the user changes exit.
func (a *Agent) tryBackup(target Route, err error) bool {
	if !sameLine(a.pendingLine, target) || a.pendingSince.IsZero() {
		a.pendingLine, a.pendingSince = target, a.now()
	}
	if errors.Is(err, ErrExitPending) && a.now().Sub(a.pendingSince) < 6*time.Second {
		return false
	}
	if !sameLine(a.primaryLine, target) {
		a.forwardingBackup = ""
		return false
	}
	return true
}

// pickLine gives the primary priority unless its forwarding probe already failed.
func (a *Agent) pickLine(lines []Route, preferred string) (*Route, bool) {
	for i := range lines {
		if preferred != "" && lines[i].Gateway == preferred && a.P.Ping(preferred) {
			return &lines[i], true
		}
	}
	for i := range lines {
		if lines[i].Gateway == preferred || !a.P.Ping(lines[i].Gateway) {
			continue
		}
		cur := ""
		if a.last != nil && a.last.Active {
			cur = a.last.Gateway
		}
		if cur != "" && cur != lines[i].Gateway {
			if i > 0 {
				a.P.Log(fmt.Sprintf("出口「%s」主线路 %s 连不上，改走备用线路 %s", lines[i].Label, lines[0].Gateway, lines[i].Gateway))
			} else {
				a.P.Log(fmt.Sprintf("出口「%s」主线路 %s 恢复，切回主线路", lines[i].Label, lines[i].Gateway))
			}
		}
		return &lines[i], true
	}
	return nil, false
}

// deviceInfo 随拉配置带给网站后台的设备信息。
func (a *Agent) deviceInfo(observed *Status) url.Values {
	v := url.Values{"cmd": {"1"}, "host": {a.P.Host()}}
	if observed == nil {
		observed = a.last
	}
	if observed != nil {
		if b, err := json.Marshal(observed); err == nil {
			v.Set("status", string(b))
		}
	}
	return v
}

// runCommands 执行后台发来的指令并逐条回报。
func (a *Agent) runCommands(token, node string, cmds []Command, observed *Status) {
	for _, c := range cmds {
		var out string
		var err error
		if c.Type == "apply" {
			out = a.describe()
			if observed != nil {
				out = "本轮未切换 XT 出口"
				if observed.Error != "" {
					out += "：" + observed.Error
				}
			}
		} else {
			out, err = a.P.RunCommand(c.Type)
		}
		ok := err == nil
		if err != nil {
			out = err.Error() + "\n" + out
		}
		a.P.Log(fmt.Sprintf("执行后台指令：%s（%s）", c.Type, map[bool]string{true: "完成", false: "失败"}[ok]))
		_ = a.API.CommandResult(token, node, c.ID, ok, out)
	}
}

// describe 当前状态的一句话（「立即检查」的结果）。
func (a *Agent) describe() string {
	st := a.last
	if st == nil {
		return "已重新检查"
	}
	if st.Mode == ModeExitPending {
		return st.Error
	}
	mode := map[string]string{"global-dns": "全局（DNS 保护）", "global": "全局", "smart": "智能分流", "list": "指定网站"}[st.Mode]
	s := "已重新检查：直连（没走出口）"
	if st.Active {
		s = fmt.Sprintf("已重新检查：走出口「%s」（%s，%s），从 %s 起", st.Label, st.Gateway, mode, st.Since)
	}
	if st.Error != "" {
		s += "\n提示：" + st.Error
	}
	return s
}

// writeStatus 写状态文件，并记下来随下一轮带给网站后台。
func (a *Agent) writeStatus(st Status) {
	st.Protected = len(a.P.LocalRules().Applications) > 0
	a.last = &st
	a.P.WriteStatus(st)
}

// rulesFor 网站上给这台设备设了分流方式就用网站的，否则用本机保存的。
func (a *Agent) rulesFor(r Route) meshrule.Settings {
	local := a.P.LocalRules()
	if len(local.Applications) > 0 {
		local.Mode = meshrule.ModeApps
		return local
	}
	switch r.Mode {
	case meshrule.ModeGlobal, meshrule.ModeSmart, meshrule.ModeList:
		local.Mode, local.Items = r.Mode, r.Items
	}
	if p, ok := a.P.(interface {
		CoreRules(meshrule.Settings) meshrule.Settings
	}); ok {
		local = p.CoreRules(local)
	}
	return local
}

// setGlobal 调整全局路由（nil 表示直连）并写状态。
func (a *Agent) setGlobal(r *Route, errMsg string) error {
	return a.setGlobalState(r, errMsg, false)
}

func (a *Agent) setGlobalState(r *Route, errMsg string, direct bool) error {
	now := a.stamp()
	gs, err := a.P.SetGlobal(r, now)
	st := Status{Error: errMsg, UpdatedAt: now, Direct: direct && err == nil && gs == nil && !a.P.CoreRunning()}
	if err != nil {
		st.Error = err.Error()
	}
	if gs != nil {
		st.Active, st.Mode, st.NetworkID, st.Label, st.Gateway, st.Since = true, meshrule.ModeGlobal, gs.NetworkID, gs.Label, gs.Gateway, gs.Since
	}
	a.writeStatus(st)
	return err
}

// applyCore 智能分流 / 指定网站：撤掉全局路由，按规则运行分流内核。
func (a *Agent) applyCore(r Route, rules meshrule.Settings) error {
	if a.P.GlobalActive() {
		a.setGlobal(nil, "")
	}
	now := a.stamp()
	if err := a.P.StartCore(r, rules); err != nil {
		if errors.Is(err, ErrExitPending) {
			a.coreGW, a.coreSince = "", ""
			a.writeStatus(Status{Mode: ModeExitPending, NetworkID: r.NetworkID, Label: r.Label, Gateway: r.Gateway,
				Error: ErrExitPending.Error(), UpdatedAt: now})
			return err
		}
		a.P.Log("分流没能启动：" + err.Error())
		a.stopCore()
		a.writeStatus(Status{Error: err.Error(), UpdatedAt: now})
		return err
	}
	if a.coreGW != r.Gateway || a.coreSince == "" {
		a.coreGW, a.coreSince = r.Gateway, now
		a.P.Log(fmt.Sprintf("分流走出口：%s（%s，%s）", r.Label, r.Gateway, rules.Mode))
	}
	a.writeStatus(Status{Active: true, Mode: rules.Mode, NetworkID: r.NetworkID, Label: r.Label, Gateway: r.Gateway,
		Since: a.coreSince, Error: a.P.CoreWarning(), UpdatedAt: now})
	return nil
}

func (a *Agent) stopCore() {
	a.P.StopCore()
	a.coreGW, a.coreSince = "", ""
}

// report 状态有变化或隔一段时间才回报，避免每 30 秒打一次网站。
// 键里带出口编号：同一网络换了出口，网站已把选择重置为等待生效，要马上再报一次。
func (a *Agent) report(token, node, networkID string, exitID int, ok bool, msg string) {
	key := fmt.Sprintf("%s|%d|%v|%s", networkID, exitID, ok, msg)
	if token == "" || (key == a.lastReport && a.now().Sub(a.reportedAt) < ReportInterval) {
		return
	}
	if a.API.Report(token, node, networkID, ok, msg) == nil {
		a.lastReport, a.reportedAt = key, a.now()
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
