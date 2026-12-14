package main

// Linux 上的系统操作。每轮判断由 meshagent.Agent 决定（与 Windows 版共用）。

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshroute"
	"pinming-remote/internal/meshrule"
)

const (
	etcDir   = "/etc/xtmesh"
	varDir   = "/var/lib/xtmesh"
	logPath  = "/var/log/xtmesh.log"
	coreDir  = "/usr/local/lib/xtmesh" // 分流内核和首次使用的规则、地理数据
	binPath  = "/usr/local/bin/xtmesh"
	unitPath = "/etc/systemd/system/xtmesh.service"
)

func tokenPath() string  { return filepath.Join(etcDir, "token") }
func rulesPath() string  { return filepath.Join(etcDir, "rules.json") }
func statusPath() string { return filepath.Join(varDir, "status.json") }
func statePath() string  { return filepath.Join(varDir, "global.json") }

func loadToken() string {
	b, _ := os.ReadFile(tokenPath())
	return strings.TrimSpace(string(b))
}

// globalState 全局模式已加好的路由，落盘后用于精确撤销。
type globalState struct {
	NetworkID string   `json:"networkId"`
	Label     string   `json:"label"`
	Gateway   string   `json:"gateway"`
	Dev       string   `json:"dev"`
	Bypass    []string `json:"bypass"`
	OrigGW    string   `json:"origGw"`
	OrigDev   string   `json:"origDev"`
	Since     string   `json:"since"`
}

type linuxPlatform struct {
	cur           *globalState
	core          *coreRunner
	selfIPs       []string
	legacy        *coreRunner
	legacyEnabled bool
	legacyError   string
}

func newPlatform() *linuxPlatform {
	_, err := os.Stat(legacyFlag())
	return &linuxPlatform{core: &coreRunner{}, legacy: &coreRunner{}, legacyEnabled: err == nil}
}

func (p *linuxPlatform) Token() string { return loadToken() }

func (p *linuxPlatform) ZeroTier() (string, []string) {
	out, _ := ztCli("info")
	node := ""
	if f := strings.Fields(out); len(f) >= 3 && f[1] == "info" {
		node = f[2]
	}
	nets, _ := ztCli("listnetworks")
	return node, meshroute.ParseNetworks(nets)
}

// Ping 发 3 个包，有一个回来就算通（跨境线路晚高峰常有两三成丢包）。
func (p *linuxPlatform) Ping(ip string) bool {
	return exec.Command("ping", "-c", "3", "-i", "0.3", "-W", "2", "-q", ip).Run() == nil
}

func probeLatency(ip string) int {
	if net.ParseIP(ip) == nil {
		return -1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ping", "-n", "-c", "2", "-i", "0.2", "-W", "1", "-w", "3", ip)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, _ := cmd.Output()
	return meshagent.ParsePingLatency(string(out))
}

func (p *linuxPlatform) LocalRules() meshrule.Settings {
	st := meshrule.Settings{Mode: meshrule.ModeGlobal}
	if b, err := os.ReadFile(rulesPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Mode != meshrule.ModeSmart && st.Mode != meshrule.ModeList {
		st.Mode = meshrule.ModeGlobal
	}
	return st
}

func (p *linuxPlatform) GlobalActive() bool { return p.cur != nil }
func (p *linuxPlatform) CoreRunning() bool  { return p.core.running() }
func (p *linuxPlatform) CoreWarning() string {
	return ""
}

func (p *linuxPlatform) StopCore() {
	p.core.stop()
	if p.cur == nil {
		unprotectInbound()
	}
}

func (p *linuxPlatform) WriteStatus(st meshagent.Status) {
	if p.legacyEnabled && st.Active {
		if err := p.ensureLegacy(st); err != nil {
			if p.legacyError != err.Error() {
				logLine("兼容代理：" + err.Error())
			}
			p.legacyError = err.Error()
		} else {
			p.legacyError = ""
		}
	} else {
		p.legacy.stopProcess()
		p.legacyError = ""
	}
	writeJSON(statusPath(), st)
}

func (p *linuxPlatform) Host() string {
	h, _ := os.Hostname()
	return h
}

// RunCommand 网站后台「组网助手」发来的远程指令。
func (p *linuxPlatform) RunCommand(typ string) (string, error) {
	switch typ {
	case "diagnose":
		return p.proxyDiagnosis()
	case "repair-proxy":
		return p.repairProxy()
	case "proxy-off":
		return p.disableLegacy()
	case "test":
		return unlockReport()
	case "log":
		return tailLog(100)
	case "update":
		v, err := selfUpdate()
		if err != nil {
			return "", err
		}
		if v == "" {
			return "已是最新版本 " + AppVersion, nil
		}
		// 先把结果回报给网站，过几秒再退出，由 systemd 用新程序拉起
		time.AfterFunc(3*time.Second, func() { logLine("已更新到 " + v + "，重启后台"); os.Exit(0) })
		return "已更新到 " + v + "，后台几秒后用新版本重启", nil
	case "uninstall":
		// 卸载要停掉本服务，在本服务里做会把自己连同卸载一起结束，交给 systemd 临时单元执行
		run, err := exec.LookPath("systemd-run")
		if err != nil {
			return "", fmt.Errorf("本机没有 systemd-run，请登录服务器执行 xtmesh uninstall")
		}
		unit := "xtmesh-uninstall-" + strconv.FormatInt(time.Now().Unix(), 10)
		// 先把结果回报给网站，过几秒再开始卸载
		time.AfterFunc(3*time.Second, func() {
			logLine("后台远程卸载")
			if out, err := exec.Command(run, "--unit="+unit, "--collect", "--quiet", binPath, "uninstall").CombinedOutput(); err != nil {
				logLine("远程卸载启动失败：" + err.Error() + " " + strings.TrimSpace(string(out)))
			}
		})
		return "几秒后卸载 XT组网助手：恢复直连、退出登录，ZeroTier 保留。日志在 " + logPath, nil
	}
	return "", fmt.Errorf("不支持的操作：%s", typ)
}
func (p *linuxPlatform) Log(msg string) { logLine(msg) }

func (p *linuxPlatform) global() *meshagent.GlobalState {
	if p.cur == nil {
		return nil
	}
	return &meshagent.GlobalState{NetworkID: p.cur.NetworkID, Label: p.cur.Label, Gateway: p.cur.Gateway, Since: p.cur.Since}
}

// SetGlobal 全局模式。每轮都把整套路由重新 replace 一遍：被系统删掉的会自己补回。
func (p *linuxPlatform) SetGlobal(r *meshagent.Route, now string) (*meshagent.GlobalState, error) {
	if r == nil {
		if p.cur != nil {
			clearGlobal(p.cur)
			logLine("恢复直连：" + p.cur.Label)
			p.cur = nil
			if !p.core.running() {
				unprotectInbound()
			}
		}
		saveGlobal(nil)
		return nil, nil
	}
	dev, _, err := ztDevFor(r.Gateway)
	if err != nil {
		return p.dropGlobal(err)
	}
	orig, err := originalRoute()
	if err != nil {
		return p.dropGlobal(err)
	}
	if err := protectInbound(orig); err != nil {
		return p.dropGlobal(err)
	}
	bypass := meshroute.ParsePeers(ztCliOut("-j", "peers"))
	bypass = append(bypass, p.siteIPs()...)
	keep := map[string]bool{}
	for _, ip := range bypass {
		keep[ip] = true
		if _, err := ipCmd("route", "replace", ip+"/32", "via", orig.GW, "dev", orig.Dev); err != nil {
			return p.dropGlobal(err)
		}
	}
	if p.cur != nil {
		for _, ip := range p.cur.Bypass {
			if !keep[ip] {
				_, _ = ipCmd("route", "del", ip+"/32", "via", p.cur.OrigGW)
			}
		}
		if p.cur.Gateway != r.Gateway {
			clearSplit(p.cur.Gateway)
		}
	}
	missing := p.cur != nil && p.cur.Gateway == r.Gateway && (!hasRoute("0.0.0.0/1", r.Gateway) || !hasRoute("128.0.0.0/1", r.Gateway))
	for _, dst := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		if _, err := ipCmd("route", "replace", dst, "via", r.Gateway, "dev", dev); err != nil {
			return p.dropGlobal(err)
		}
	}
	since := now
	switch {
	case p.cur != nil && p.cur.Gateway == r.Gateway:
		since = p.cur.Since
		if missing {
			logLine("出口路由被系统清掉了（多半是网卡重置或 ZeroTier 重启），已重新添加")
		}
	default:
		logLine(fmt.Sprintf("走出口：%s（%s）", r.Label, r.Gateway))
	}
	p.cur = &globalState{NetworkID: r.NetworkID, Label: r.Label, Gateway: r.Gateway, Dev: dev, Bypass: bypass,
		OrigGW: orig.GW, OrigDev: orig.Dev, Since: since}
	saveGlobal(p.cur)
	return p.global(), nil
}

// dropGlobal 设不上时撤掉已有的全局路由，返回原因。
func (p *linuxPlatform) dropGlobal(err error) (*meshagent.GlobalState, error) {
	if p.cur != nil {
		clearGlobal(p.cur)
		logLine("恢复直连：" + p.cur.Label)
		p.cur = nil
	}
	if !p.core.running() {
		unprotectInbound()
	}
	saveGlobal(nil)
	return nil, err
}

func clearSplit(gw string) {
	for _, dst := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		_, _ = ipCmd("route", "del", dst, "via", gw)
	}
}

func clearGlobal(st *globalState) {
	clearSplit(st.Gateway)
	for _, ip := range st.Bypass {
		_, _ = ipCmd("route", "del", ip+"/32", "via", st.OrigGW)
	}
}

// StartCore 智能分流 / 指定网站。
func (p *linuxPlatform) StartCore(r meshagent.Route, rules meshrule.Settings) error {
	dev, ztNets, err := ztDevFor(r.Gateway)
	if err != nil {
		return err
	}
	orig, err := originalRoute()
	if err != nil {
		return err
	}
	if err := protectInbound(orig); err != nil {
		return err
	}
	exclude := []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"}
	for _, n := range ztNets {
		if !contains(exclude, n) {
			exclude = append(exclude, n)
		}
	}
	host := ""
	if u, e := url.Parse(apiBase); e == nil {
		host = u.Hostname()
	}
	o := meshrule.Options{
		Settings:   rules,
		ExitIface:  dev,
		Exclude:    exclude,
		SelfDomain: host,
		SelfIPs:    p.siteIPs(),
		RuleBase:   apiBase + "/downloads/mesh-rules",
		// gvisor：TCP 也在内核程序里处理，不经过系统防火墙（宝塔、ufw 默认拒绝入站，mixed 会把连接全拦掉）
		Stack:     "gvisor",
		SystemDNS: systemDNS(),
	}
	if u, err := user.Lookup("zerotier-one"); err == nil {
		if uid, err := strconv.Atoi(u.Uid); err == nil && uid != 0 {
			o.ExcludeUIDs = []int{uid}
		}
	}
	return p.core.ensure(o, r.Gateway, dev)
}

// systemDNS 本机原来的上游 DNS（云服务器的内网 DNS）。systemd-resolved 的本地 127.0.0.53
// 不能用，取它真正转发去的地址。
func systemDNS() []string {
	var out []string
	for _, f := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		out = parseNameservers(string(b))
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// parseNameservers resolv.conf 里的 IPv4 nameserver，跳过 127.x。
func parseNameservers(conf string) []string {
	var out []string
	for _, ln := range strings.Split(conf, "\n") {
		f := strings.Fields(ln)
		if len(f) >= 2 && f[0] == "nameserver" {
			if ip := net.ParseIP(f[1]).To4(); ip != nil && !ip.IsLoopback() {
				out = append(out, ip.String())
			}
		}
	}
	return out
}

// siteIPs 本站真实 IPv4；分流时系统 DNS 返回 198.18 段假 IP，丢掉沿用上次的。
func (p *linuxPlatform) siteIPs() []string {
	host := ""
	if u, e := url.Parse(apiBase); e == nil {
		host = u.Hostname()
	}
	var real []string
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if v4 := ip.To4(); v4 != nil && !(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) && meshroute.IsPublicIPv4(v4.String()) {
				real = append(real, v4.String())
			}
		}
	}
	if len(real) > 0 {
		p.selfIPs = real
	}
	return p.selfIPs
}

// cleanupLeftovers 后台启动、卸载、xtmesh off 时：按记录撤掉全局路由，结束残留内核，撤掉策略路由。
func cleanupLeftovers(why string) {
	stopStrayCore()
	if st := loadGlobal(); st != nil {
		clearGlobal(st)
		logLine(why + "：已撤掉全局路由，恢复直连")
	}
	saveGlobal(nil)
	unprotectInbound()
	writeJSON(statusPath(), meshagent.Status{UpdatedAt: time.Now().Format("2006-01-02 15:04:05")})
}

func loadGlobal() *globalState {
	b, err := os.ReadFile(statePath())
	if err != nil {
		return nil
	}
	var st globalState
	if json.Unmarshal(b, &st) != nil || st.Gateway == "" {
		return nil
	}
	return &st
}

func saveGlobal(st *globalState) {
	if st == nil {
		_ = os.Remove(statePath())
		return
	}
	writeJSON(statePath(), st)
}

func loadStatus() meshagent.Status {
	var st meshagent.Status
	if b, err := os.ReadFile(statusPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func writeJSON(path string, v any) {
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func logLine(msg string) {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0640)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ztCli 调用 zerotier-cli（Linux 上需 root）。
func ztCli(args ...string) (string, error) {
	bin, err := exec.LookPath("zerotier-cli")
	if err != nil {
		return "", err
	}
	out, err := exec.Command(bin, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func ztCliOut(args ...string) string {
	out, _ := ztCli(args...)
	return out
}
