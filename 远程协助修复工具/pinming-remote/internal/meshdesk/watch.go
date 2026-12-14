package meshdesk

// 后台（XTMeshHelper.exe --watch）：登录时由计划任务以最高权限拉起，不开窗口。
// 每 10 秒检查一次；保存时在 250ms 内唤醒，工作期间的请求留到下一轮：
//   - 选了出口且出口 ping 得通 → 全局模式加出口路由；智能分流 / 指定网站模式启动分流内核（core.go）；
//   - 没选、退出登录、出口连续 3 次不通 → 撤掉路由，恢复直连。
// 生效情况回报给网站，并写 status.json 给窗口显示。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/boxsso"
	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshclash"
	"pinming-remote/internal/meshcorecheck"
	"pinming-remote/internal/meshroute"
	"pinming-remote/internal/meshrule"
	"pinming-remote/internal/meshtimezone"
	"pinming-remote/internal/meshtransport"
	"pinming-remote/internal/meshwake"
	"pinming-remote/internal/update"
	"pinming-remote/internal/winsys"
	"pinming-remote/internal/ztsetup"
)

func statePath() string         { return filepath.Join(dataDir(), "routes.json") }
func statusPath() string        { return filepath.Join(dataDir(), "status.json") }
func kickPath() string          { return filepath.Join(dataDir(), "kick") }
func processedKickPath() string { return filepath.Join(dataDir(), "processed-kick") }

// routeStatus 后台写、窗口读的本机出口状态。
type routeStatus = meshagent.Status

func runWatch() {
	if HostProduct == "xtbox" && winsys.StandaloneMeshInstalled() {
		return
	}
	name, _ := windows.UTF16PtrFromString(`Global\XTMeshHelperWatch`)
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return
	}
	if err != nil {
		watchLog("无法建立全机后台单实例保护：" + err.Error())
		return
	}
	if h != 0 {
		defer windows.CloseHandle(h)
	}
	// 上次异常退出或重启前留下的记录：路由多半已不在，按记录撤一遍再开始
	executable, _ := os.Executable()
	product := "XT组网助手"
	if HostProduct == "xtbox" {
		product = "XT盒子组网"
	}
	watchLog(fmt.Sprintf("后台启动：%s %s，PID %d，路径 %s", product, AppVersion, os.Getpid(), executable))
	// Remove only this installation's orphan core before withdrawing escape
	// routes. A live owner's core is never taken over.
	platform := &winPlatform{core: newCoreRunner()}
	defer platform.core.stopProcess()
	traffic := &programTrafficMonitor{}
	platform.traffic = traffic
	go traffic.run(context.Background())
	client := apiClient()
	latency := meshagent.NewLatencyReporter(pingMs, client.ReportLatency)
	go latency.Run(context.Background())
	agent := &meshagent.Agent{P: platform, API: client, Latency: latency}
	platform.agent = agent
	for {
		if HostProduct == "xtbox" && winsys.StandaloneMeshInstalled() {
			return
		}
		err := reapOrphanedCore()
		if err == nil {
			clearRoutes("后台启动")
			err = platform.cleanupTransport()
		}
		if err == nil {
			break
		}
		watchLog("网络恢复尚未完成，保留记录并稍后重试：" + err.Error())
		status := routeStatus{Error: "网络恢复待重试：" + err.Error(), UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
		writeJSON(statusPath(), status)
		agent.PollOnly(status)
		meshwake.Wait(kickPath(), meshwake.Snapshot(kickPath()), 10*time.Second, 250*time.Millisecond)
	}
	for {
		if HostProduct == "xtbox" && winsys.StandaloneMeshInstalled() {
			return
		}
		observed := meshwake.Snapshot(kickPath())
		overlay, overlayErr := readZeroTierRoutes()
		if overlayErr == nil {
			platform.zeroTierRoutes = overlay
		}
		platform.zeroTierRoutesErr = overlayErr
		handled, err := platform.syncClash()
		if err == nil && !handled {
			err = platform.syncProtection()
		}
		if err != nil {
			platform.protectionFailure(err)
			handled = true
		}
		if !handled {
			agent.Once()
		}
		platform.checkTakeoverAfterRound()
		if handled {
			agent.PollOnly(loadStatus())
		}
		platform.syncExitTimeZone(observed)
		_ = os.WriteFile(processedKickPath(), observed, 0600)
		interval := 10 * time.Second
		if platform.core.running() && time.Now().Before(platform.core.dnsWaitUntil) {
			interval = 750 * time.Millisecond
		}
		meshwake.Wait(kickPath(), observed, interval, 250*time.Millisecond)
	}
}

// kickWatch 窗口里改了选择后让后台马上处理；后台没在跑就把计划任务拉起来。
func kickWatch() {
	if HostProduct == "xtbox" && winsys.StandaloneMeshInstalled() {
		return
	}
	_ = os.MkdirAll(dataDir(), 0700)
	_ = meshwake.Signal(kickPath())
	// An already running portable watcher must never wake an installed legacy task.
	name, _ := windows.UTF16PtrFromString(`Global\XTMeshHelperWatch`)
	if handle, e := windows.OpenMutex(windows.SYNCHRONIZE, false, name); e == nil {
		windows.CloseHandle(handle)
		return
	} else if e == windows.ERROR_ACCESS_DENIED {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "schtasks", "/Query", "/TN", watchTaskName(), "/XML")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	xmlData, e := command.Output()
	exe, _ := os.Executable()
	if e == nil && meshcorecheck.TaskMatches(xmlData, exe) {
		_, _ = winsys.RunHidden(8*time.Second, "schtasks", "/Run", "/TN", watchTaskName())
	} else {
		watchLog("当前候选后台未运行；未启动其他路径的旧版计划任务，请使用本包 Start-Test.cmd")
	}

}

// winPlatform Windows 上的系统操作：route.exe 改路由、XTMeshCore.exe 分流内核。
// 每轮怎么判断由 meshagent.Agent 决定（与 Linux 版共用）。
type winPlatform struct {
	traffic              *programTrafficMonitor
	clashActivating      bool
	pendingHandoffStatus *meshagent.Status
	agent                *meshagent.Agent
	clashRetryAfter      time.Time
	fallbackReady        bool
	fallbackError        string
	clashMonitor         meshclash.Monitor
	clashPID             uint32
	clashAttempts        []clashAttempt
	clashTakeover        bool
	clashSafe            bool
	clashBypassPath      string
	claudeProxyConflict  bool
	zeroTierRoutes       zeroTierRoutes
	zeroTierRoutesErr    error
	dnsCoreReady         bool
	dnsMode              string
	dnsGateway           string
	dnsRegional          netip.AddrPort
	guardApplications    []byte
	guardSignature       []byte
	guardChecked         time.Time
	browserGuardPaths    []string
	browserGuardChecked  time.Time
	exitTimeZoneGeo      meshtimezone.Observation
	exitTimeZoneGeoAt    time.Time
	exitTimeZoneGeoErr   error
	exitLanguageApplied  string
	localeReloginNotice  string
	browserRestarts      map[string]*browserLocaleRestart
	cur                  *meshroute.State // 全局模式已加的路由
	core                 *coreRunner
	transport            *meshtransport.Manager
	transportSeed        []string  // Stable while TUN runs; endpoint refresh uses host routes.
	selfIPs              []string  // 本站真实地址
	boxTried             time.Time // 上次借 XT盒子登录的时间
}

// Token 没登录过助手窗口、只在 XT盒子里登录了也能用：每 10 分钟最多借一次盒子的登录。
func (p *winPlatform) Token() string {
	if HostProduct == "xtbox" {
		return boxsso.BoxToken()
	}
	if t := loadToken(); t != "" {
		return t
	}
	if time.Since(p.boxTried) < 10*time.Minute || boxsso.OptedOut(dataDir()) {
		return ""
	}
	p.boxTried = time.Now()
	s, err := boxsso.Handoff(apiBase, "meshhelper", "XTMeshHelper/"+AppVersion, deviceName())
	if err != nil || s == nil || saveToken(s.Token) != nil {
		return ""
	}
	watchLog("已用 XT盒子的账号登录")
	return s.Token
}

func (p *winPlatform) ZeroTier() (string, []string) {
	return ztsetup.Query("").NodeID, meshroute.ParseNetworks(winsys.RunZeroTierCli("listnetworks"))
}

func (p *winPlatform) Ping(ip string) bool           { return ping(ip) }
func (p *winPlatform) LocalRules() meshrule.Settings { return loadRuleSettings() }
func (p *winPlatform) GlobalActive() bool            { return p.cur != nil }
func (p *winPlatform) CoreRunning() bool             { return p.core.running() }
func (p *winPlatform) StopCore() {
	p.core.stop()
	p.markDNSOffline()
	// Retain the physical escape paths if the old TUN could not be stopped.
	if !p.core.running() {
		p.clearTransport()
	}
}
func (p *winPlatform) WriteStatus(st meshagent.Status) {
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if st.Active && p.dnsCoreReady && st.Gateway == p.dnsGateway && st.Mode == p.dnsMode {
		if p.dnsRegional.IsValid() {
			st.RegionalDNSAddress, st.RegionalDNSPort = p.dnsRegional.Addr().String(), p.dnsRegional.Port()
		}
	}
	if p.clashActivating && st.Active {
		saved := st
		p.pendingHandoffStatus = &saved
		st.Active = false
		st.Mode = "handoff"
		st.Error = "XT 内核已就绪，正在验证所选出口 HTTPS，尚未确认接手成功"
	}
	writeJSON(statusPath(), st)
}
func (p *winPlatform) Log(msg string) { watchLog(msg) }

func (p *winPlatform) Host() string {
	h, _ := os.Hostname()
	return h
}

// RunCommand 网站后台「组网助手」发来的远程指令。后台进程是以最高权限运行的计划任务，可以直接静默安装。
func (p *winPlatform) RunCommand(typ string) (string, error) {
	switch typ {
	case "test":
		return unlockText(), nil
	case "log":
		b, err := os.ReadFile(filepath.Join(dataDir(), "watch.log"))
		if err != nil {
			return "", fmt.Errorf("还没有日志")
		}
		lines := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
		if len(lines) > 100 {
			lines = lines[len(lines)-100:]
		}
		// Current status is separate from historical log entries and contains no
		// access tokens or core configuration. Include it for remote verification
		// after a protection update, even when the watcher has no recent errors.
		status, _ := json.Marshal((&App{}).ApplicationProtectionStatus())
		traffic := ""
		if p.traffic != nil {
			view := p.traffic.snapshot()
			view.Programs = nil // Remote diagnostics omit program names and targets.
			value, _ := json.Marshal(view)
			traffic = "\n程序流量采集状态：" + string(value)
		}
		return "当前网络保护状态：" + string(status) + traffic + "\n\n最近后台日志：\n" + strings.Join(lines, "\n"), nil
	case "update":
		if HostProduct == "xtbox" {
			return "组网功能随 XT盒子更新，请在盒子中检查更新", nil
		}
		info, err := update.CheckAppAuth(apiBase, "meshhelper", AppVersion, 10*time.Second)
		if err != nil {
			return "", fmt.Errorf("检查更新失败：%v", err)
		}
		if info == nil {
			return "已是最新版本 " + AppVersion, nil
		}
		path, err := update.DownloadAuth(info, loadToken(), os.TempDir(), 10*time.Minute, nil)
		if err != nil {
			return "", fmt.Errorf("下载失败：%v", err)
		}
		// 先把结果回报给网站，过几秒再静默安装（安装包会结束本程序，装完重新拉起后台）
		time.AfterFunc(3*time.Second, func() {
			watchLog("后台远程更新到 " + info.Version)
			cmd := exec.Command(path, "/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART")
			_ = cmd.Start()
		})
		return "已下载 " + info.Version + "，几秒后静默安装，装完自动重启", nil
	case "uninstall":
		return remoteUninstall()
	}
	return "", fmt.Errorf("不支持的操作：%s", typ)
}

const uninstallTaskName = "XTMeshHelperUninstall"

// remoteUninstall 网站后台远程卸载。卸载程序会 schtasks /End 本后台任务，从本进程直接拉起会被一起结束，
// 所以写个批处理交给一次性的 SYSTEM 计划任务去跑，跑完删掉任务和批处理。
func remoteUninstall() (string, error) {
	if HostProduct == "xtbox" {
		return "", fmt.Errorf("组网已包含在 XT盒子中，请在 Windows 应用列表中卸载 XT盒子")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	unins, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "unins*.exe"))
	if len(unins) == 0 {
		return "", fmt.Errorf("没找到卸载程序，这台可能是绿色版，请到电脑上直接删除程序文件夹")
	}
	sort.Strings(unins)
	bat := filepath.Join(os.Getenv("ProgramData"), uninstallTaskName+".cmd")
	script := "@echo off\r\nchcp 65001 >nul\r\n" +
		"\"" + unins[len(unins)-1] + "\" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART\r\n" +
		"schtasks /Delete /F /TN " + uninstallTaskName + " >nul 2>&1\r\n" +
		"del \"%~f0\"\r\n"
	if err := os.WriteFile(bat, []byte(script), 0600); err != nil {
		return "", fmt.Errorf("写卸载脚本失败：%v", err)
	}
	if out, err := winsys.RunHidden(15*time.Second, "schtasks", "/Create", "/F", "/TN", uninstallTaskName,
		"/SC", "ONCE", "/ST", "00:00", "/RU", "SYSTEM", "/RL", "HIGHEST", "/TR", bat); err != nil {
		_ = os.Remove(bat)
		return "", fmt.Errorf("创建卸载任务失败：%v %s", err, out)
	}
	// 先把结果回报给网站，过几秒退出登录再开始卸载（卸载程序会撤掉出口路由，恢复直连）
	time.AfterFunc(3*time.Second, func() {
		watchLog("后台远程卸载")
		if token := loadToken(); token != "" {
			_ = call("POST", "/api/desktop/logout", token, nil, nil)
		}
		boxsso.OptOut(dataDir())
		if out, err := winsys.RunHidden(15*time.Second, "schtasks", "/Run", "/TN", uninstallTaskName); err != nil {
			watchLog("远程卸载启动失败：" + err.Error() + " " + out)
		}
	})
	return "几秒后卸载 XT组网助手：恢复直连、退出登录，ZeroTier 保留", nil
}

func (p *winPlatform) CoreWarning() string {
	if other := otherTunRunning(); other != "" && !(p.clashSafe && (other == "verge-mihomo" || other == "clash-verge")) {
		return "检测到 " + other + " 在运行，它的虚拟网卡会和分流抢流量，建议关掉它的虚拟网卡模式"
	}
	return ""
}

func (p *winPlatform) global() *meshagent.GlobalState {
	if p.cur == nil {
		return nil
	}
	return &meshagent.GlobalState{NetworkID: p.cur.NetworkID, Label: p.cur.Label, Gateway: p.cur.Gateway, Since: p.cur.Since}
}

// SetGlobal 调整全局路由到期望状态（nil 表示直连）并落盘。
func (p *winPlatform) SetGlobal(r *meshagent.Route, now string) (*meshagent.GlobalState, error) {
	var err error
	var want meshroute.Want
	if r != nil {
		want, err = buildWant(*r)
	}
	if r == nil || err != nil {
		if p.cur != nil {
			if cerr := meshroute.Clear(runRoute, p.cur); cerr == nil {
				watchLog("恢复直连：" + p.cur.Label)
				p.cur = nil
			} else if err == nil {
				err = cerr
			}
		}
		saveState(p.cur)
		return p.global(), err
	}
	// 休眠唤醒、网卡重置后系统会删掉 ZeroTier 网卡上的路由：按记录撤干净再整套重加，开始时间不变
	since := ""
	if p.cur != nil {
		if table, _ := runRouteTable(); meshroute.Missing(table, p.cur) {
			watchLog("出口路由被系统清掉了（多半是休眠唤醒或网卡重置），重新添加")
			since = p.cur.Since
			_ = meshroute.Clear(runRoute, p.cur)
			p.cur = nil
		}
	}
	was := p.cur
	p.cur, err = meshroute.Apply(runRoute, p.cur, want, now)
	if err == nil && since != "" {
		p.cur.Since = since
	} else if err == nil && (was == nil || was.Gateway != want.Gateway) {
		watchLog(fmt.Sprintf("走出口：%s（%s）", want.Label, want.Gateway))
	}
	saveState(p.cur)
	return p.global(), err
}

// StartCore 智能分流 / 指定网站：按规则运行分流内核。
func (p *winPlatform) StartCore(r meshagent.Route, rules meshrule.Settings) error {
	{
		if other := otherTunRunning(); other != "" && !(p.clashSafe && (other == "verge-mihomo" || other == "clash-verge")) {
			return fmt.Errorf("检测到其他 VPN/TUN：%s，请先关闭其虚拟网卡模式", other)
		}
	}
	if p.zeroTierRoutesErr != nil {
		return p.zeroTierRoutesErr
	}
	adapter := p.zeroTierRoutes.ifaces[strings.ToLower(r.NetworkID)]
	iface, idx, exclude, err := exitIface(r.Gateway, adapter)
	if err != nil {
		return err
	}
	for _, route := range p.zeroTierRoutes.overlay {
		if prefix := route.Prefix.String(); !contains(exclude, prefix) {
			exclude = append(exclude, prefix)
		}
	}
	host := ""
	if u, e := url.Parse(apiBase); e == nil {
		host = u.Hostname()
	}
	managedDNS := dnsProtectionEnabled(rules)
	var regionalDNS netip.AddrPort
	if managedDNS && (r.RegionalDNS != nil || r.RegionalDNSPort != 0) {
		address, port := r.Gateway, r.RegionalDNSPort // Compatibility with CS1.3.15's server configuration.
		if r.RegionalDNS != nil {
			address, port = r.RegionalDNS.Address, r.RegionalDNS.Port
		}
		ip, err := netip.ParseAddr(address)
		if err != nil || !ip.Is4() || !ip.IsPrivate() || port < 1024 {
			return fmt.Errorf("该出口在当前 ZeroTier 网络没有可用的地区递归 DNS")
		}
		regionalDNS = netip.AddrPortFrom(ip, port)
	}
	// Two exits can share one ZeroTier adapter and produce identical core configs.
	// Stop the old core before moving the route so its DoH connections cannot
	// survive the switch. The existing DNS block stays in place during startup.
	p.core.onChanging = func() error {
		p.markDNSOffline()
		return p.applyProtection(rules, 0, netip.Addr{})
	}
	if managedDNS && p.core.running() && p.core.ifRoute != [2]string{r.Gateway, fmt.Sprint(idx)} {
		watchLog(fmt.Sprintf("DNS 防护已开启，切换出口路由 %s → %s，重新验证加密 DNS", p.core.ifRoute[0], r.Gateway))
		if err := p.core.onChanging(); err != nil {
			return err
		}
		if err := p.core.stopProcess(); err != nil {
			return err
		}
	}
	if err := p.prepareTransport(); err != nil {
		return fmt.Errorf("ZeroTier 连接保护未就绪：%w", err)
	}
	p.core.onTUNReady = func(luid uint64) error {
		peer, _ := netip.ParseAddr(p.core.dnsPeer())
		return p.applyProtection(rules, luid, peer)
	}
	err = p.core.ensure(meshrule.Options{DisableDNSListener: true,
		Settings:     rules,
		WindowsDNS:   managedDNS,
		ZeroTierDNS:  p.zeroTierRoutes.dns,
		RegionalDNS:  regionalDNS,
		ExitIface:    iface,
		Exclude:      exclude,
		SelfDomain:   host,
		SelfIPs:      p.siteIPs(host),
		TransportIPs: p.transportSeed,
		RuleBase:     apiBase + "/downloads/mesh-rules",
	}, r.Gateway, idx, !p.clashTakeover, p.zeroTierRoutes.overlay)
	if err != nil && !errors.Is(err, meshagent.ErrExitPending) {
		return err
	}
	if err != nil && p.dnsCoreReady {
		p.markDNSOffline()
		if guardErr := p.syncProtection(); guardErr != nil {
			return guardErr
		}
	}
	// Verify again with TUN routes present. Never report a healthy exit if the
	// automatic TUN routing has captured its own transport.
	if transportErr := p.transport.Sync(nil); transportErr != nil {
		return fmt.Errorf("检查 ZeroTier 直连通道失败：%w", transportErr)
	}
	if err != nil {
		return err
	}
	if managedDNS {
		// ensure now waits for controller, usable TUN and both DNS transports.
		p.dnsCoreReady = true
		p.dnsMode, p.dnsGateway, p.dnsRegional = rules.Mode, r.Gateway, regionalDNS
	}
	p.guardApplications, _ = json.Marshal(rules.Applications)
	return p.syncProtection()
}

// siteIPs 本站真实 IPv4。内核运行时系统 DNS 返回的是 198.18 段的假 IP，丢掉，沿用上次查到的
// （后台启动时会先结束残留内核，第一次查到的一定是真实地址）。
func (p *winPlatform) siteIPs(host string) []string {
	var real []string
	if dnsProtectionEnabled(loadRuleSettings()) {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if ips, e := bootstrapSiteIPs(ctx); e == nil {
			p.selfIPs = ips
		}
		return p.selfIPs
	}
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if v4 := ip.To4(); v4 != nil && !(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) {
				real = append(real, v4.String())
			}
		}
	}
	if len(real) > 0 {
		p.selfIPs = real
	}
	return p.selfIPs
}

// exitIface 出口所在的本机 ZeroTier 网卡（名称、编号）和不进虚拟网卡的网段（内网 + 各 ZeroTier 网段）。
func exitIface(gateway, adapter string) (string, int, []string, error) {
	gw := net.ParseIP(gateway).To4()
	if gw == nil {
		return "", 0, nil, fmt.Errorf("出口地址无效：%s", gateway)
	}
	exclude := []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"}
	name, idx := "", 0
	ifs, err := net.Interfaces()
	if err != nil {
		return "", 0, nil, err
	}
	for _, ifc := range ifs {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			isExit := strings.EqualFold(ifc.Name, adapter) && ipn.Contains(gw)
			if isExit {
				name, idx = ifc.Name, ifc.Index
			}
			if isExit || strings.Contains(strings.ToLower(ifc.Name), "zerotier") {
				n := &net.IPNet{IP: ipn.IP.Mask(ipn.Mask), Mask: ipn.Mask}
				if !contains(exclude, n.String()) {
					exclude = append(exclude, n.String())
				}
			}
		}
	}
	if idx == 0 {
		return "", 0, nil, fmt.Errorf("本机不在出口所在的网段，请确认已加入网络并已授权")
	}
	return name, idx, exclude, nil
}

// buildWant 找出口所在的本机 ZeroTier 网卡、原默认网关和需要直连的公网地址。
func buildWant(r meshRoute) (meshroute.Want, error) {
	w := meshroute.Want{NetworkID: r.NetworkID, ExitID: r.ExitID, Label: r.Label, Gateway: r.Gateway}
	gw := net.ParseIP(r.Gateway).To4()
	if gw == nil {
		return w, fmt.Errorf("出口地址无效：%s", r.Gateway)
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return w, err
	}
	ifaceOf := map[string]int{} // 本机各网卡 IPv4 → 网卡编号
	ztIfs := map[int]bool{}
	for _, ifc := range ifs {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			ifaceOf[ipn.IP.To4().String()] = ifc.Index
			if ipn.Contains(gw) {
				w.IfIndex = ifc.Index
				ztIfs[ifc.Index] = true
			}
			if strings.Contains(strings.ToLower(ifc.Name), "zerotier") {
				ztIfs[ifc.Index] = true
			}
		}
	}
	if w.IfIndex == 0 {
		return w, fmt.Errorf("本机不在出口所在的网段，请确认已加入网络并已授权")
	}
	out, _ := winsys.RunHidden(8*time.Second, "route", "print", "-4", "0.0.0.0")
	for _, d := range meshroute.ParseRoutePrint(out) {
		if idx, ok := ifaceOf[d.IfaceIP]; ok && !ztIfs[idx] {
			w.OrigGateway, w.OrigIfIndex = d.Gateway, idx
			break
		}
	}
	if w.OrigGateway == "" {
		return w, fmt.Errorf("找不到本机原来的默认网关，没有改路由")
	}
	w.Bypass = meshroute.ParsePeers(winsys.RunZeroTierCli("-j", "peers"))
	if u, err := url.Parse(apiBase); err == nil {
		if ips, err := net.LookupIP(u.Hostname()); err == nil {
			for _, ip := range ips {
				if meshroute.IsPublicIPv4(ip.String()) {
					w.Bypass = append(w.Bypass, ip.String())
				}
			}
		}
	}
	return w, nil
}

// clearRoutes 按落盘记录撤掉路由（后台启动、卸载时），并清掉分流内核留下的出口网卡路由。
func clearRoutes(why string) {
	clearIfaceRoute()
	st := loadState()
	if st == nil {
		return
	}
	if err := meshroute.Clear(runRoute, st); err != nil {
		watchLog(why + "撤销路由失败：" + err.Error())
		return
	}
	saveState(nil)
	writeJSON(statusPath(), routeStatus{UpdatedAt: time.Now().Format("2006-01-02 15:04:05")})
	watchLog(why + "：已恢复直连")
}

func runRoute(args ...string) (string, error) {
	return winsys.RunHidden(10*time.Second, "route", args...)
}

// Stop after the first reply on healthy links. If it is lost, send the remaining
// two packets; keep the previous three-packet tolerance without the healthy wait.
func ping(ip string) bool { return pingWith(winsys.RunHidden, ip) }

func pingWith(run func(time.Duration, string, ...string) (string, error), ip string) bool {
	reply := func(count string, timeout time.Duration) bool {
		out, err := run(timeout, "ping", "-n", count, "-w", "1500", ip)
		return err == nil && strings.Contains(strings.ToUpper(out), "TTL=")
	}
	return reply("1", 4*time.Second) || reply("2", 6*time.Second)
}

func loadState() *meshroute.State {
	b, err := os.ReadFile(statePath())
	if err != nil {
		return nil
	}
	var st meshroute.State
	if json.Unmarshal(b, &st) != nil || st.Gateway == "" {
		return nil
	}
	return &st
}

func saveState(st *meshroute.State) {
	if st == nil {
		_ = os.Remove(statePath())
		return
	}
	writeJSON(statePath(), st)
}

func loadStatus() routeStatus {
	var st routeStatus
	if b, err := os.ReadFile(statusPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func writeJSON(path string, v any) {
	_ = os.MkdirAll(dataDir(), 0700)
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0600) == nil {
		_ = os.Rename(tmp, path)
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

func watchLog(msg string) {
	_ = os.MkdirAll(dataDir(), 0700)
	f, err := os.OpenFile(filepath.Join(dataDir(), "watch.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}
