package probe

import (
	"fmt"
	"strings"
	"time"

	"pinming-remote/internal/model"
	"pinming-remote/internal/pmnet"
	"pinming-remote/internal/pmpath"
	"pinming-remote/internal/readlock"
	"pinming-remote/internal/softmap"
)

// Line 检测日志的一行，Kind: ok / warn / bad / info / title。
type Line struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Result 一次完整诊断的结果（对应 PS 版 Invoke-Diagnose 的返回对象）。
type Result struct {
	Time        string          `json:"time"`
	HostIP      string          `json:"hostIp"`
	LockPort    int             `json:"lockPort"`
	AgentPort   int             `json:"agentPort"`
	Lines       []Line          `json:"lines"`
	LevelZt     string          `json:"levelZt"`
	LevelRun    string          `json:"levelRun"`
	LevelLock   string          `json:"levelLock"`
	SummaryZt   string          `json:"summaryZt"`
	SummaryRun  string          `json:"summaryRun"`
	SummaryLock string          `json:"summaryLock"`
	Conclusion  string          `json:"conclusion"`
	LockInfo    *model.LockInfo `json:"lockInfo"`
	// IPNames 面板下发的「受管IP → 人员名称」，协助端本地补充，与 Agent 协议无关。
	IPNames map[string]string `json:"ipNames"`
	// 下面三个供界面决定要不要给出一键修复入口。
	ZtNeedInstall     bool `json:"ztNeedInstall"`     // 本机压根没装 ZeroTier
	ZtCategoryFixable bool `json:"ztCategoryFixable"` // 网卡类别是公用，可一键改专用
	ZtNoNetwork       bool `json:"ztNoNetwork"`       // 装了但一张网都没加入
}

// PersonNames 人员名称映射及其加载状态（面板/缓存/本地文件，均可为空）。
type PersonNames struct {
	Map  map[string]string
	Note string // 界面提示，如「27 条，来自面板（更新于 08-28 13:50）」
	Warn string // 拉取失败原因（有缓存兜底时也会给出）
}

// ipWho 拼「IP 人名（机器名）」；查不到人名退回原来的「IP 机器名」。
func ipWho(names map[string]string, ip, machine string) string {
	if ip == "" {
		return machine
	}
	if who := names[ip]; who != "" {
		if machine != "" {
			return fmt.Sprintf("%s %s（%s）", ip, who, machine)
		}
		return ip + " " + who
	}
	if machine != "" {
		return ip + "  " + machine
	}
	return ip
}

func (r *Result) add(kind, text string) {
	r.Lines = append(r.Lines, Line{Kind: kind, Text: text})
}

func okBad(cond bool) string {
	if cond {
		return "ok"
	}
	return "bad"
}

// Diagnose 执行完整诊断流水线：ZeroTier → 连通性 → 运行状态 → 远程读锁 → 结论。
// persons 为面板下发的人员名称映射（可空），只影响显示。
// readLockHint 为用户手动配置的 ReadLock.exe/明文路径（可空，自动定位）。
func Diagnose(ip string, lockPort, agentPort int, persons PersonNames, readLockHint string) *Result {
	if persons.Map == nil {
		persons.Map = map[string]string{}
	}
	d := &Result{
		Time:   time.Now().Format("15:04:05"),
		HostIP: ip, LockPort: lockPort, AgentPort: agentPort,
		LevelZt: "bad", LevelRun: "bad", LevelLock: "bad",
		IPNames: persons.Map,
	}

	// ======== ZeroTier 网络检查 ========
	d.add("title", "======== ZeroTier 网络检查 ========")
	zt := LocalZeroTier()
	d.ZtNeedInstall = !zt.Installed
	if !zt.Installed {
		d.add("bad", "本机未检测到 ZeroTier（服务和命令行都不在）")
		d.add("info", "可在「ZeroTier」页点[一键安装并加入网络]，工具会自动下载安装包并加网。")
	} else {
		svcText := zt.ServiceStatus
		if zt.ServiceRunning {
			svcText = "Running"
		}
		d.add(okBad(zt.ServiceRunning), "本机 ZeroTier 服务: "+svcText)
		if zt.State != "" {
			kind := "warn"
			if zt.State == "ONLINE" {
				kind = "ok"
			}
			d.add(kind, fmt.Sprintf("本机节点: %s  版本 %s  状态 %s", zt.NodeID, zt.Version, zt.State))
		} else if zt.ServiceRunning {
			d.add("warn", "服务在跑，但 zerotier-cli 无输出（可尝试以管理员运行本工具）")
		}
		if len(zt.Networks) > 0 {
			for _, n := range zt.Networks {
				d.add("info", n)
			}
		} else {
			d.ZtNoNetwork = true
			d.add("warn", "未列出已加入的 ZeroTier 网络")
			d.add("info", "可在「ZeroTier」页点[加入网络]，工具会自动加入品茗网络锁的网络。")
		}
		if len(zt.IPs) > 0 {
			d.add("info", "本机 ZeroTier IP: "+strings.Join(zt.IPs, ", "))
		}
		if zt.Profile != "" {
			pk := "warn"
			if strings.Contains(zt.Profile, "Private") || strings.Contains(zt.Profile, "专用") {
				pk = "ok"
			}
			d.add(pk, "本机 ZeroTier 网卡网络类别: "+zt.Profile)
			if pk == "warn" {
				d.ZtCategoryFixable = true
				d.add("warn", "类别若为公用/Public，Windows 防火墙容易拦入站。建议改为专用/Private。")
				d.add("info", "在「ZeroTier」页点[一键改为专用]即可（会弹一次管理员确认）。")
			}
		}
	}

	sameLan := SameLan(ip, zt.IPs)
	if len(zt.IPs) > 0 && !sameLan {
		d.add("warn", fmt.Sprintf("本机 ZeroTier IP 与锁主机 %s 不在同一网段，可能未加入 team 网", ip))
	}

	// ======== 连通锁主机 ========
	d.add("title", "")
	d.add("title", fmt.Sprintf("======== 连通锁主机 %s ========", ip))
	ping := Ping(ip, 2)
	if ping.Ok {
		d.add("ok", fmt.Sprintf("ping %s  通  平均 %s", ip, ping.Detail))
	} else {
		d.add("bad", fmt.Sprintf("ping %s  不通  %s", ip, ping.Detail))
	}

	tcpLock := TCPOpen(ip, lockPort, 2500*time.Millisecond)
	if tcpLock {
		d.add("ok", fmt.Sprintf("TCP %s:%d  通", ip, lockPort))
	} else {
		d.add("bad", fmt.Sprintf("TCP %s:%d  不通", ip, lockPort))
	}

	lockURL := fmt.Sprintf("http://%s:%d/", ip, lockPort)
	httpLock := HTTPAlive(lockURL, 4*time.Second)
	if httpLock.Ok {
		d.add("ok", "测试网络锁服务连接开始")
		d.add("ok", fmt.Sprintf("访问 %s  %s", lockURL, httpLock.Detail))
		d.add("ok", "网络锁服务已开启")
	} else {
		d.add("bad", fmt.Sprintf("访问 %s  失败: %s", lockURL, httpLock.Detail))
	}

	tcpAgent := TCPOpen(ip, agentPort, 2500*time.Millisecond)
	agentLoop := false
	targetIsThisPc := ip == "127.0.0.1" || contains(zt.IPs, ip)
	if !tcpAgent && targetIsThisPc {
		agentLoop = TCPOpen("127.0.0.1", agentPort, 800*time.Millisecond)
	}
	switch {
	case tcpAgent:
		d.add("ok", fmt.Sprintf("TCP %s:%d Agent  通", ip, agentPort))
	case agentLoop:
		d.add("warn", fmt.Sprintf("TCP %s:%d Agent  不通，但本机 127.0.0.1:%d 已通", ip, agentPort, agentPort))
		d.add("warn", fmt.Sprintf("Agent 是开着的，被防火墙拦住了。%d 有品茗现成规则，%d 没有。", lockPort, agentPort))
		d.add("info", "在锁主机以管理员重启一次 PinmingLockAgent.exe（会自动放行防火墙），或手动放行该端口。")
	case tcpLock:
		d.add("warn", fmt.Sprintf("TCP %s:%d Agent  不通", ip, agentPort))
		d.add("warn", fmt.Sprintf("网络锁 %d 是通的。若锁主机上 Agent 已显示「已启动」，几乎一定是防火墙拦了 %d。", lockPort, agentPort))
		d.add("info", "在锁主机以管理员重启一次 PinmingLockAgent.exe（会自动放行防火墙），然后回到这里再点检测。")
	default:
		d.add("warn", fmt.Sprintf("TCP %s:%d Agent  不通（锁主机上可能未启动助手）", ip, agentPort))
	}

	// Agent 接口
	var health *model.Health
	var status *model.Status
	var info *model.LockInfo
	agentVerOld := false
	agentVer := ""
	if tcpAgent {
		base := fmt.Sprintf("http://%s:%d", ip, agentPort)
		health = FetchHealth(base+"/health", 4*time.Second)
		status = FetchStatus(base+"/status", 10*time.Second)
		info = FetchLockInfo(base+"/lockinfo", 20*time.Second)

		if health != nil {
			agentVer = health.AgentVer
		}
		agentVerOld = AgentVerOld(agentVer)
		if agentVerOld {
			verText := "版本过旧（/health 无 agentVer 字段）"
			if agentVer != "" {
				verText = "版本 " + agentVer
			}
			d.add("bad", fmt.Sprintf("锁主机 Agent %s，低于 1.4.0，读锁走的还是旧逻辑！", verText))
			d.add("warn", "请把新版 PinmingLockAgent.exe 复制到锁主机，关掉旧 Agent 后重新运行。")
		} else {
			d.add("ok", "锁主机 Agent 版本 "+agentVer)
		}
	}

	// 总数/到期兜底：锁主机日志无授权明文时，用本机 LockTool（兼容 RockTool）明文合并。
	// 只读日志，不在检测循环里启动 LockTool.exe。MergeInto 成功会清掉 info.Error。
	var localAuth *readlock.LocalAuth
	if info != nil && info.PmAgent {
		localAuth = readlock.MergeInto(info, readLockHint)
	}
	if info != nil && info.Error != "" {
		d.add("warn", "Agent /lockinfo: "+info.Error)
	}

	// ======== 运行状态 ========
	d.add("title", "")
	d.add("title", "======== 运行状态 ========")
	if status != nil && status.Kind == "status" {
		d.add("ok", fmt.Sprintf("锁主机: %s  采集时间 %s", status.Host, status.GeneratedAt))
		zts := strPtr(status.ZeroTier.Service)
		d.add(okWarn(zts == "Running"), "对端 ZeroTier 服务: "+orText(zts, "未知"))
		if zi := strPtr(status.ZeroTier.Info); zi != "" {
			d.add("info", zi)
		}
		for _, n := range status.ZeroTier.Networks {
			if n != "" {
				d.add("info", n)
			}
		}
		if len(status.ZeroTier.AdapterIPs) > 0 {
			d.add("info", "对端 ZeroTier IP: "+strings.Join(status.ZeroTier.AdapterIPs, ", "))
		}
		pms := strPtr(status.Pinming.Service)
		d.add(okBad(pms == "Running"), "PMNetService: "+orText(pms, "未找到"))
		if len(status.Pinming.Processes) > 0 {
			for _, pr := range status.Pinming.Processes {
				d.add("info", fmt.Sprintf("  进程 %s  PID %d  内存 %d KB", pr.Name, pr.PID, pr.MemKB))
			}
		} else {
			d.add("warn", "未看到 PMNetService / PMNetServer 进程")
		}
		for _, ln := range status.Pinming.Listen {
			d.add("info", "  监听 "+ln)
		}
		d.add(okBad(status.Pinming.Loopback7800), fmt.Sprintf("锁主机本机 127.0.0.1:7800 => %v", status.Pinming.Loopback7800))
		d.add(okWarn(status.Pinming.Loopback7799), fmt.Sprintf("锁主机本机 127.0.0.1:7799 => %v", status.Pinming.Loopback7799))
		if fw := strPtr(status.Firewall.ZtProfile); fw != "" {
			fk := "warn"
			if strings.Contains(fw, "Private") || strings.Contains(fw, "专用") {
				fk = "ok"
			}
			d.add(fk, "对端 ZeroTier 网卡网络类别: "+fw)
		}
	} else {
		d.add("warn", "没有 Agent /status，只能从本机侧做黑盒判断：")
		switch {
		case ping.Ok && tcpLock:
			d.add("ok", fmt.Sprintf("ping 通且 %d 通 → 对端 ZeroTier 和网络锁服务都在工作", lockPort))
		case ping.Ok && !tcpLock:
			d.add("bad", fmt.Sprintf("ping 通但 %d 不通 → 多半是 PMNetService 没监听，或对端防火墙拦了 %d", lockPort, lockPort))
		default:
			d.add("bad", "ping 不通 → 先修 ZeroTier，再查锁服务")
		}
		d.add("info", "要看对端内部状态：在锁主机以管理员运行 PinmingLockAgent.exe（启动时会自动放行防火墙）。")
	}

	// ======== 远程读锁 ========
	d.add("title", "")
	d.add("title", "======== 远程读锁 ========")
	if persons.Note != "" {
		d.add("info", "人员名称: "+persons.Note)
	}
	if persons.Warn != "" {
		d.add("warn", persons.Warn)
	}
	softCount := 0
	if info != nil {
		softCount = len(info.Softwares)
	}
	switch {
	case info != nil && info.PmAgent && info.Error == "" && (info.LockNumber != "" || softCount > 0):
		if info.LockNumber != "" {
			d.add("ok", "加密锁号："+info.LockNumber)
		}
		if info.HardwareID != "" {
			d.add("ok", "硬件编号："+info.HardwareID)
		}
		if info.Company != "" {
			d.add("info", "公司："+info.Company)
		}
		if info.AuthSource != "" {
			d.add("ok", "授权明文来源："+info.AuthSource)
		} else if strings.Contains(info.Source, "log") {
			d.add("ok", "来源：锁主机服务日志（申请Token记录）")
		}
		if info.Note != "" {
			d.add("info", info.Note)
		}
		if localAuth != nil {
			src := localAuth.Source
			if src == "" {
				src = "读锁明文"
			}
			d.add("ok", fmt.Sprintf("总数/到期来自本机%s（读锁时间 %s）：%s", src, localAuth.Time, localAuth.Path))
			d.add("info", "授权有变动时，用「授权明细」页的[重新读取网络锁]启动 LockTool，读完再点检测。")
		} else {
			d.add("warn", "未找到本机读锁明文（LockTool\\error.log），总数/到期为空。")
			if box := pmpath.InstalledBox(); box == nil {
				d.add("warn", "本机没装品茗盒子，官方 LockTool.exe 也就不存在。")
				d.add("info", "到「授权明细」页点[一键安装品茗盒子]（安装包由管理面板下发并校验），装完再读一次锁。")
			} else {
				d.add("info", fmt.Sprintf("先点「重新读取网络锁」启动 LockTool（锁主机 %s:%d），再点检测。", ip, lockPort))
				d.add("info", "入口在「授权明细」页；品茗盒子装在非常规目录时会弹窗让你手动定位一次，之后记住。")
			}
		}
		// 实时在线：锁服务端口的已建立 TCP 连接（真实客户端 IP，断开即消失）
		if len(info.LiveOnline.Clients) > 0 {
			d.add("ok", fmt.Sprintf("实时在线（锁服务TCP连接）：%d 台", len(info.LiveOnline.Clients)))
			for _, lc := range info.LiveOnline.Clients {
				d.add("info", fmt.Sprintf("      %s  连接数 %d", ipWho(persons.Map, lc.IP, lc.Machine), lc.Conns))
			}
		} else {
			d.add("info", "实时在线：当前无客户端与锁服务保持TCP连接")
		}
		d.add("title", "加密锁软件授权信息：")
		for i, s := range info.Softwares {
			sn := s.SoftName
			if sn == "" {
				sn = softmap.Name(s.SoftID)
			}
			nodeTxt := ""
			if s.Used != nil || s.Total != nil {
				nodeTxt = fmt.Sprintf("  已用/总数: %s/%s", intText(s.Used), intText(s.Total))
				if s.Available != nil {
					nodeTxt += fmt.Sprintf("  剩余: %d", *s.Available)
				}
			}
			expTxt := ""
			if s.Expire != "" {
				expTxt = "  到期: " + s.Expire
			}
			kind := "info"
			if s.Total != nil && s.Used != nil && *s.Total > 0 && *s.Used > 0 && *s.Used >= *s.Total {
				kind = "bad"
			}
			d.add(kind, fmt.Sprintf("  %d. %s  (ID %s)%s%s", i+1, sn, s.SoftID, nodeTxt, expTxt))
			for _, c := range s.Clients {
				d.add("info", fmt.Sprintf("      在线: %s  %s", ipWho(persons.Map, c.IP, c.Machine), c.LastActive))
			}
		}
		if softCount == 0 {
			d.add("warn", "Agent 已连通，但授权列表为空")
		}
	case info != nil && info.Error != "":
		d.add("warn", "Agent 已连通，读锁返回: "+info.Error)
		if httpLock.Ok {
			d.add("info", fmt.Sprintf("%d 服务是开的。读锁明细取决于锁是否插好、是否被服务独占。", lockPort))
		}
		if localAuth == nil {
			d.add("info", fmt.Sprintf("也可在协助端本机点「重新读取网络锁」（锁主机 %s:%d）补齐总数/到期。", ip, lockPort))
		}
	case httpLock.Ok:
		d.add("warn", "网络锁服务已开启，但读不到授权明细。")
		d.add("info", fmt.Sprintf("%d 对外是加密接口，本工具不解密。请在锁主机启动只读 Agent 后重新检测。", lockPort))
	default:
		d.add("bad", "未读到锁信息。")
	}

	// ======== 分层结论 ========
	switch {
	case !zt.Installed || !zt.ServiceRunning:
		d.LevelZt, d.SummaryZt = "bad", "本机 ZeroTier 未运行"
	case zt.State != "" && zt.State != "ONLINE":
		d.LevelZt, d.SummaryZt = "warn", "本机状态 "+zt.State
	case !ping.Ok && !tcpLock && !tcpAgent:
		d.LevelZt, d.SummaryZt = "bad", "本机在线，对端 ping 不通"
	case !ping.Ok:
		d.LevelZt, d.SummaryZt = "ok", "端口已通（ping 被拦，可忽略）"
	default:
		d.LevelZt, d.SummaryZt = "ok", "通路正常  "+ping.Detail
	}
	if !sameLan && len(zt.IPs) > 0 {
		if d.LevelZt == "ok" {
			d.LevelZt = "warn"
		}
		if !strings.Contains(d.SummaryZt, "网段") {
			d.SummaryZt += "（网段可能不一致）"
		}
	}

	switch {
	case httpLock.Ok || tcpLock:
		d.LevelRun = "ok"
		d.SummaryRun = fmt.Sprintf("网络锁 :%d 已开启", lockPort)
		if !tcpAgent {
			d.SummaryRun += "；Agent 端口被拦或未开"
		} else if status != nil {
			pms := strPtr(status.Pinming.Service)
			if pms != "" && pms != "Running" {
				d.LevelRun = "warn"
				d.SummaryRun = fmt.Sprintf("%d 通，但 PMNetService=%s", lockPort, pms)
			}
		}
	case ping.Ok:
		d.LevelRun, d.SummaryRun = "bad", fmt.Sprintf(":%d 无响应", lockPort)
	default:
		d.LevelRun, d.SummaryRun = "bad", "网络未通，尚未测到服务"
	}

	d.LevelLock, d.SummaryLock = classifyLockLevel(info, softCount, tcpAgent, agentVerOld, httpLock.Ok)

	pm := pmnet.Inspect(readLockHint, pmnet.Expected{Host: ip, Port: lockPort}, 3*time.Second)
	d.add("title", "")
	d.add("title", "======== 本机网络锁设置（PmNet）========")
	d.add(pm.Level, pm.Summary)
	if pm.ExePath != "" {
		d.add("info", "PmNet.exe: "+pm.ExePath)
	}
	if pm.ConfigPath != "" {
		d.add("info", "jencli.ini: "+pm.ConfigPath)
	}
	if pm.LoadNetURL != "" {
		d.add("info", "LoadNetUrl: "+pm.LoadNetURL+"  Online="+orText(pm.Online, "（缺）"))
	}
	if pm.NeedRepair {
		d.add("info", "到「网络锁设置」页可备份后一键修复（不改 LockTool/RockTool 下的 ini）。")
	}

	switch {
	case d.LevelZt == "bad":
		d.Conclusion = d.SummaryZt + "。"
	case d.LevelRun == "bad":
		d.Conclusion = d.SummaryRun + "。"
	case d.LevelLock == "warn" || d.LevelLock == "bad":
		d.Conclusion = d.SummaryLock + "。"
	default:
		d.Conclusion = "网络、锁服务、读锁均正常。"
	}
	d.add("title", "")
	d.add("title", "======== 结论 ========")
	ck := "ok"
	if d.LevelZt == "bad" || d.LevelRun == "bad" {
		ck = "bad"
	} else if d.LevelLock != "ok" {
		ck = "warn"
	}
	d.add(ck, d.Conclusion)

	d.LockInfo = info
	return d
}

// classifyLockLevel 远程读锁档：有授权项才算 ok。
// 仅有锁号、或 Agent 报 Error 且授权列表为空，一律 warn——服务日志里常有 LockCode
// 但当前无人申请 Token，不能据此说「读锁均正常」。
func classifyLockLevel(info *model.LockInfo, softCount int, tcpAgent, agentVerOld, httpOk bool) (level, summary string) {
	switch {
	case info != nil && info.Error != "" && softCount == 0:
		return "warn", "Agent 已通，暂无授权明细（锁主机未读过锁，或当前无人在用）"
	case info != nil && softCount > 0:
		if info.LockNumber != "" {
			return "ok", fmt.Sprintf("%s  授权 %d 项", info.LockNumber, softCount)
		}
		if strings.Contains(info.Source, "log") {
			return "ok", fmt.Sprintf("服务日志 %d 项", softCount)
		}
		return "ok", fmt.Sprintf("授权 %d 项", softCount)
	case tcpAgent && agentVerOld:
		return "warn", "Agent 版本过旧，请更新锁主机 Agent"
	case info != nil && info.Error != "":
		return "warn", "Agent 已通，暂无授权明细（锁主机未读过锁，或当前无人在用）"
	case tcpAgent:
		return "warn", "Agent 已通，尚无授权明细"
	case httpOk:
		return "warn", "服务开着，明细需 Agent"
	default:
		return "bad", "未读到锁"
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func strPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func orText(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func okWarn(cond bool) string {
	if cond {
		return "ok"
	}
	return "warn"
}

func intText(p *int) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}
