package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/ztsetup"
)

// ConnectCheck 对外连通自检的一项。
type ConnectCheck struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Hint   string `json:"hint"`
	CanFix bool   `json:"canFix"`
}

// ConnectReport 对外连通自检结果。
type ConnectReport struct {
	Checks []ConnectCheck `json:"checks"`
	OK     bool           `json:"ok"`
}

func (a *App) apiPort() int {
	if a.bs != nil && a.bs.APIPort > 0 {
		return a.bs.APIPort
	}
	return proto.DefaultAPIPort
}

func (a *App) discPort() int {
	if a.bs != nil && a.bs.DiscoveryPort > 0 {
		return a.bs.DiscoveryPort
	}
	return proto.DefaultDiscoveryPort
}

func netIsPrivate(cat string) bool {
	c := strings.TrimSpace(cat)
	if c == "" {
		return true
	}
	return strings.EqualFold(c, "Private") || strings.Contains(c, "专用") ||
		strings.EqualFold(c, "Domain") || strings.Contains(c, "域")
}

func probeHelloWait(ip string, port int, d time.Duration) error {
	if ip == "" || port <= 0 {
		return fmt.Errorf("没有可探测的地址")
	}
	u := "http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + "/api/hello"
	cli := &http.Client{Timeout: d, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := cli.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env proto.Resp
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("返回不是储存端 hello")
	}
	if !env.Success {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = "hello 未成功"
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func doctorZeroTierIPs() []string {
	var ips []string
	for _, addr := range winsys.ZeroTierAddrs() {
		ip := addr.IP.String()
		if !slices.Contains(ips, ip) {
			ips = append(ips, ip)
		}
	}
	return ips
}

func missingZeroTierListeners(st proto.ServerStatus, ips []string) []string {
	listening := st.ListenAddrs
	if len(listening) == 0 {
		listening = []string{st.ListenIP}
	}
	var missing []string
	for _, ip := range ips {
		if !slices.Contains(listening, ip) {
			missing = append(missing, ip)
		}
	}
	return missing
}

// helloFailures probes every local ZeroTier address within one probe timeout.
func helloFailures(ips []string, port int, timeout time.Duration, probe func(string, int, time.Duration) error) []string {
	results := make([]error, len(ips))
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Go(func() {
			results[i] = probe(ip, port, timeout)
		})
	}
	wg.Wait()
	var failures []string
	for i, err := range results {
		if err != nil {
			failures = append(failures, ips[i]+"（"+err.Error()+"）")
		}
	}
	return failures
}

func connectMemberProblem(o Overview) string {
	if !o.ServiceAlive || len(o.ZeroTierAddrs) == 0 {
		return ""
	}
	port := o.Status.APIPort
	if port <= 0 {
		port = proto.DefaultAPIPort
	}
	if missing := missingZeroTierListeners(o.Status, o.ZeroTierAddrs); len(missing) > 0 {
		return "储存端未监听虚拟网地址 " + strings.Join(missing, "、") + "。请到「本机」点一键修复。"
	}
	if failures := helloFailures(o.ZeroTierAddrs, port, 1200*time.Millisecond, probeHelloWait); len(failures) > 0 {
		return "虚拟网地址探测失败：" + strings.Join(failures, "、") + "。请到「本机」点一键修复。"
	}
	return ""
}

// ConnectDoctor 检查成员连 7820 所需的本机条件。
func (a *App) ConnectDoctor() ConnectReport {
	checks := []ConnectCheck{
		a.checkDoctorAdmin(),
		a.checkDoctorService(),
		a.checkDoctorZeroTier(),
		a.checkDoctorListen(),
		a.checkDoctorHello(),
		a.checkDoctorFirewall(),
		a.checkDoctorPrivate(),
	}
	ok := true
	for _, c := range checks {
		if !c.OK {
			ok = false
		}
	}
	return ConnectReport{Checks: checks, OK: ok}
}

// FixConnect 补防火墙、改专用、重启服务后再探测 hello。
func (a *App) FixConnect() (string, error) {
	if !winsys.IsAdmin() {
		return "", fmt.Errorf("请右键「以管理员身份运行」后再点一键修复")
	}
	var notes []string
	st, settingsErr := a.GetSettings()
	lanOn := settingsErr == nil && st.LANDirectOn() && len(winsys.LANAddrs()) > 0
	// 与服务一致：虚拟网段 + 局域网直连时的本地子网，别把局域网放行冲掉
	var firewallFailed bool
	if remote := firewallRemote(winsys.ZeroTierAddrs(), lanOn); remote != "" {
		if err := winsys.EnsureFirewallRule(fwRuleAPI, a.apiPort(), "TCP", remote); err != nil {
			firewallFailed = true
			notes = append(notes, "TCP 防火墙："+err.Error())
		} else {
			notes = append(notes, "已放行 TCP "+strconv.Itoa(a.apiPort()))
		}
		if err := winsys.EnsureFirewallRule(fwRuleDiscovery, a.discPort(), "UDP", remote); err != nil {
			firewallFailed = true
			notes = append(notes, "UDP 防火墙："+err.Error())
		}
	}
	cat := winsys.ZeroTierNetworkCategory()
	if cat != "" && !netIsPrivate(cat) {
		if err := winsys.SetZeroTierPrivate(); err != nil {
			notes = append(notes, "网络类别："+err.Error())
		} else {
			notes = append(notes, "已把网卡改为专用")
		}
	}
	if a.bs == nil || strings.TrimSpace(a.bs.Root) == "" {
		return strings.Join(notes, "。"), fmt.Errorf("请先设置项目库目录")
	}
	if _, err := license.Check(a.bs.Root, time.Now()); err != nil {
		return strings.Join(notes, "。"), err
	}
	var err error
	if serviceState() == "未安装" {
		_, err = a.InstallService()
	} else {
		_, err = a.RestartService()
	}
	if err != nil {
		return strings.Join(notes, "。"), err
	}
	notes = append(notes, "服务已重启")
	a.waitAlive(12 * time.Second)
	ips := doctorZeroTierIPs()
	if len(ips) == 0 {
		return strings.Join(notes, "。"), fmt.Errorf("还没有虚拟网 IP，请到「网络」加入并授权后再修")
	}
	if failures := helloFailures(ips, a.apiPort(), 3*time.Second, probeHelloWait); len(failures) > 0 {
		return strings.Join(notes, "。"), fmt.Errorf("修复后以下虚拟网地址仍无法访问：%s", strings.Join(failures, "、"))
	}
	if firewallFailed {
		return strings.Join(notes, "。"), fmt.Errorf("本机虚拟网地址已能访问，防火墙配置有失败项：%s", strings.Join(notes, "。"))
	}
	notes = append(notes, "已从本机验证："+strings.Join(ips, "、"))
	return strings.Join(notes, "。"), nil
}

func (a *App) checkDoctorAdmin() ConnectCheck {
	c := ConnectCheck{ID: "admin", Name: "管理员权限"}
	if winsys.IsAdmin() {
		c.OK = true
		c.Detail = "当前以管理员运行"
		return c
	}
	c.Detail = "当前不是管理员"
	c.Hint = "请右键本程序 → 「以管理员身份运行」，否则补防火墙和重启服务会失败"
	return c
}

func (a *App) checkDoctorService() ConnectCheck {
	c := ConnectCheck{ID: "service", Name: "储存端服务"}
	st := serviceState()
	alive := a.cli != nil && a.cli.alive()
	if st == "运行中" && alive {
		c.OK = true
		c.Detail = "本机 127.0.0.1:" + strconv.Itoa(a.apiPort()) + " 可连"
		return c
	}
	c.Detail = "状态：" + st
	if !alive && st == "运行中" {
		c.Detail = "服务显示运行中，但本机管理接口连不上"
	}
	c.Hint = "到上方安装或启动服务。一键修复会尝试启动并重启。"
	c.CanFix = winsys.IsAdmin() && (st != "未安装" || (a.bs != nil && a.bs.Root != ""))
	return c
}

func (a *App) checkDoctorZeroTier() ConnectCheck {
	c := ConnectCheck{ID: "zerotier", Name: "ZeroTier"}
	if !winsys.ZeroTierInstalled() {
		c.Detail = "本机未安装 ZeroTier"
		c.Hint = "请到「网络」安装并加入已购买的网络"
		return c
	}
	ips := doctorZeroTierIPs()
	if len(ips) == 0 {
		c.Detail = "已安装，但还没有虚拟网 IP"
		if st := ztsetup.Query(""); st.NetStatus != "" {
			c.Detail += "（" + st.NetStatus + "）"
		}
		c.Hint = "请确认已加入网络并在管理面板里通过审核"
		return c
	}
	c.OK = true
	c.Detail = strings.Join(ips, "、")
	return c
}

func (a *App) checkDoctorListen() ConnectCheck {
	c := ConnectCheck{ID: "listen", Name: "监听地址"}
	ips := doctorZeroTierIPs()
	if len(ips) == 0 {
		c.Detail = "还没有虚拟网 IP，无法对外监听"
		c.Hint = "先加入 ZeroTier 并拿到地址，服务会自动重绑，也可点一键修复"
		c.CanFix = winsys.IsAdmin()
		return c
	}
	if a.cli == nil || !a.cli.alive() {
		c.Detail = "服务未运行，读不到监听地址"
		c.CanFix = winsys.IsAdmin()
		c.Hint = "一键修复会启动或重启服务"
		return c
	}
	var st proto.ServerStatus
	if err := a.cli.get("/api/admin/status", &st); err != nil {
		c.Detail = "读取监听地址失败：" + err.Error()
		return c
	}
	missing := missingZeroTierListeners(st, ips)
	if len(missing) == 0 {
		c.OK = true
		c.Detail = "正在听 " + strings.Join(st.ListenAddrs, "、")
		if c.Detail == "正在听 " {
			c.Detail = "对外地址 " + st.ListenIP
		}
		return c
	}
	c.Detail = "未监听：" + strings.Join(missing, "、")
	c.Hint = "一键修复会重启服务并重新监听虚拟网地址。"
	c.CanFix = winsys.IsAdmin()
	return c
}

func (a *App) checkDoctorHello() ConnectCheck {
	c := ConnectCheck{ID: "hello", Name: "本机探测 hello"}
	ips := doctorZeroTierIPs()
	if len(ips) == 0 {
		c.Detail = "没有虚拟网 IP，跳过"
		c.Hint = "与用户端访问的是同一条 http://虚拟网IP:端口/api/hello"
		return c
	}
	if failures := helloFailures(ips, a.apiPort(), 3*time.Second, probeHelloWait); len(failures) > 0 {
		c.Detail = strings.Join(failures, "、")
		c.Hint = "一键修复会补防火墙、改专用并重启服务。"
		c.CanFix = winsys.IsAdmin()
		return c
	}
	c.OK = true
	c.Detail = "本机可达：" + strings.Join(ips, "、")
	return c
}

func (a *App) checkDoctorFirewall() ConnectCheck {
	c := ConnectCheck{ID: "firewall", Name: "防火墙"}
	if len(winsys.ZeroTierAddrs()) == 0 {
		c.Detail = "没有虚拟网段时不开放 7820（避免暴露到办公网）"
		c.OK = true
		return c
	}
	if winsys.FirewallRuleExists(fwRuleAPI) {
		c.OK = true
		c.Detail = "已有规则「" + fwRuleAPI + "」"
		return c
	}
	c.Detail = "缺少入站规则「" + fwRuleAPI + "」"
	c.Hint = "需要管理员权限补规则，来源限定 ZeroTier 网段"
	c.CanFix = winsys.IsAdmin()
	return c
}

func (a *App) checkDoctorPrivate() ConnectCheck {
	c := ConnectCheck{ID: "private", Name: "网络类别"}
	cat := winsys.ZeroTierNetworkCategory()
	if cat == "" {
		c.OK = true
		c.Detail = "未读到网卡类别"
		return c
	}
	if netIsPrivate(cat) {
		c.OK = true
		c.Detail = cat
		return c
	}
	c.Detail = "当前是「" + cat + "」，Windows 会收紧入站"
	c.Hint = "建议设为专用"
	c.CanFix = winsys.IsAdmin()
	return c
}
