package meshdesk

// 智能分流内核（mihomo，改名 XTMeshCore.exe 随安装包放在程序目录的 core\ 下）。
// 由后台进程启动和看管：配置变了就重启，退出了就拉起；放进作业对象，后台进程一退内核跟着退，
// 不会留下没人管的虚拟网卡。改名是为了卸载、结束进程时不误伤用户自己的 Clash。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshaudit"
	"pinming-remote/internal/meshcorecheck"
	"pinming-remote/internal/meshdns"
	"pinming-remote/internal/meshguard"
	"pinming-remote/internal/meshroute"
	"pinming-remote/internal/meshrule"
	"pinming-remote/internal/meshtunaddr"
	"pinming-remote/internal/winsys"
	"pinming-remote/internal/ztsetup"
)

const (
	coreExeName    = "XTMeshCore.exe"
	coreController = "127.0.0.1:19190"
	// 出口网卡上的备用默认路由：跃点数很大，平时不会被选中，只供绑定 ZeroTier 网卡的内核出站使用
	coreIfaceMetric = "9000"
	// The server agent syncs member forwarding rules every minute, with jitter.
	exitDNSWait = 90 * time.Second
)

var errCoreDNS = errors.New("XTMesh 已就绪，本地 DNS 上游响应尚未就绪")

func rulesPath() string   { return filepath.Join(dataDir(), "rules.json") }
func coreHome() string    { return filepath.Join(dataDir(), "core") }
func ifRoutePath() string { return filepath.Join(dataDir(), "core-route.txt") }

// loadRuleSettings 窗口保存的分流方式；没设置过就是全局。
func loadRuleSettings() meshrule.Settings {
	st := meshrule.Settings{Mode: meshrule.ModeGlobal}
	if b, err := os.ReadFile(rulesPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Mode != meshrule.ModeSmart && st.Mode != meshrule.ModeList && st.Mode != meshrule.ModeApps {
		st.Mode = meshrule.ModeGlobal
	}
	return st
}

// coreRunner 后台进程里唯一的内核实例。
type coreRunner struct {
	onTUNReady     func(uint64) error
	onChanging     func() error
	ipv6Overlay    []meshguard.OverlayRoute
	fakeIPRange    string
	rejectedRanges map[string]bool
	cmd            *exec.Cmd
	exited         chan struct{}
	config         []byte
	job            windows.Handle
	secret         string
	audit          *meshaudit.Writer
	auditGateway   string
	ifRoute        [2]string // 已加的出口网卡默认路由：网关、网卡编号
	dnsWaitRoute   [2]string
	dnsWaitUntil   time.Time
	forwardChecked time.Time
	forwardIndex   int
	ipv6GuardPath  string
}

func newCoreRunner() *coreRunner {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	c := &coreRunner{secret: hex.EncodeToString(b)}
	if job, err := windows.CreateJobObject(nil, nil); err == nil {
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err == nil {
			c.job = job
		} else {
			windows.CloseHandle(job)
		}
	}
	return c
}

func (c *coreRunner) running() bool {
	if c.cmd == nil {
		return false
	}
	select {
	case <-c.exited:
		return false
	default:
		return true
	}
}

// ensure 按期望配置运行内核；配置没变且还在运行就什么都不做。
func (c *coreRunner) ensure(o meshrule.Options, gateway string, ifIndex int, waitForExit bool, overlay []meshguard.OverlayRoute) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = c.ensureOnce(o, gateway, ifIndex, waitForExit, overlay)
		if !meshtunaddr.IsAddressCollision(err) {
			return err
		}
		if c.rejectedRanges == nil {
			c.rejectedRanges = map[string]bool{}
		}
		c.rejectedRanges[c.fakeIPRange] = true
		if stopErr := c.stopProcess(); stopErr != nil {
			return fmt.Errorf("TUN IPv4 地址冲突，旧内核无法退出：%w", stopErr)
		}
		watchLog("TUN IPv4 地址池 " + c.fakeIPRange + " 冲突，保持原有保护并更换未占用地址池")
	}
	return err
}

func (c *coreRunner) ensureOnce(o meshrule.Options, gateway string, ifIndex int, waitForExit bool, overlay []meshguard.OverlayRoute) error {
	o.Controller, o.Secret = coreController, c.secret
	zeroTierPath := ""
	if o.WindowsDNS {
		path, err := winsys.ServiceImage(ztsetup.ServiceName)
		if err == nil {
			switch strings.ToLower(filepath.Base(path)) {
			case "zerotier-one_x64.exe", "zerotier-one_x86.exe", "zerotier-one_arm64.exe", "zerotier-one.exe":
				zeroTierPath = path
			}
		}
		o.WindowsIPv6Guard = zeroTierPath != ""
	}
	var ipv6Overlay []meshguard.OverlayRoute
	if o.WindowsIPv6Guard {
		// Resolve ownership before dropping pending entries: a new pending
		// child must invalidate a cached parent permission and rebuild the guard.
		for _, route := range meshguard.TrustedOverlayRoutes(overlay) {
			if route.Prefix.Addr().Is6() {
				ipv6Overlay = append(ipv6Overlay, route)
			}
		}
	}
	if c.fakeIPRange != "" {
		o.FakeIPRange = c.fakeIPRange
	}
	cfg, err := meshrule.Config(o)
	if err != nil {
		return err
	}
	if err := c.setIfaceRoute(gateway, ifIndex); err != nil {
		return err
	}
	if c.running() && bytes.Equal(cfg, c.config) && strings.EqualFold(c.ipv6GuardPath, zeroTierPath) && slices.Equal(c.ipv6Overlay, ipv6Overlay) {
		err := c.ready(o.WindowsDNS)
		if err == nil {
			c.dnsWaitUntil = time.Time{}
			if c.audit != nil && gateway != c.auditGateway {
				fmt.Fprintf(c.audit, "XT_POLICY time=%s gateway=%s mode=%s rulesVersion=%d\n", time.Now().Format(time.RFC3339), gateway, o.Mode, meshrule.ApplicationRuleVersion)
				c.auditGateway = gateway
			}
			return nil
		}
		if waitForExit && c.dnsWaitRoute == c.ifRoute && !c.dnsWaitUntil.IsZero() && errors.Is(err, errCoreDNS) {
			return c.dnsStartupResult(err)
		}
	}
	if c.onChanging != nil {
		if err := c.onChanging(); err != nil {
			return err
		}
	}
	c.forwardChecked = time.Time{}
	c.forwardIndex = ifIndex
	if err := c.stopProcess(); err != nil {
		return err
	}
	if err := reapOrphanedCore(); err != nil {
		return err
	}
	occupied, entries, err := meshtunaddr.Occupied()
	if err != nil {
		return c.startFailure(err)
	}
	c.fakeIPRange, err = meshtunaddr.Select(occupied, c.rejectedRanges)
	if err != nil {
		return c.startFailure(err)
	}
	o.FakeIPRange = c.fakeIPRange
	cfg, err = meshrule.Config(o)
	if err != nil {
		return err
	}
	watchLog("选择 XTMesh TUN / DNS 地址池：" + c.fakeIPRange)
	if err := meshcorecheck.CheckPort(coreController); err != nil {
		return c.startFailure(err)
	}
	if !o.WindowsDNS && !o.DisableDNSListener {
		if err := meshdns.CheckAvailable("127.0.0.1:1053"); err != nil {
			return c.startFailure(err)
		}
	}
	if err := prepareCoreHome(); err != nil {
		return err
	}
	writeJSON(filepath.Join(coreHome(), "tun-address.json"), map[string]any{"version": AppVersion, "selected": c.fakeIPRange, "dnsPeer": c.dnsPeer(), "dnsOSListener": false, "occupied": entries, "rejected": c.rejectedRanges, "updatedAt": time.Now().Format(time.RFC3339)})
	cfgPath := filepath.Join(coreHome(), "config.yaml")
	if err := os.WriteFile(cfgPath, cfg, 0600); err != nil {
		return err
	}
	logf, logErr := meshaudit.Open(filepath.Join(coreHome(), "core.log"), 8*1024*1024)
	if logErr != nil {
		return fmt.Errorf("无法写入连接审计记录：%w", logErr)
	}
	fmt.Fprintf(logf, "XT_POLICY time=%s gateway=%s mode=%s rulesVersion=%d\n", time.Now().Format(time.RFC3339), gateway, o.Mode, meshrule.ApplicationRuleVersion)
	corePath := coreExe()
	var closeIPv6Guard func()
	if o.WindowsIPv6Guard {
		closeIPv6Guard, err = meshguard.StartIPv6Guard(zeroTierPath, corePath, ipv6Overlay...)
		if err != nil {
			logf.Close()
			return c.startFailure(fmt.Errorf("建立兼容 ZeroTier 的 IPv6 保护失败：%w", err))
		}
		watchLog("IPv6 出口保护已就绪，已为 ZeroTier 服务保留 UDP 传输")
	} else if o.WindowsDNS {
		watchLog("未确认 ZeroTier 服务进程路径，使用内核严格路由")
	}
	cmd := exec.Command(corePath, "-d", coreHome(), "-f", cfgPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if logf != nil {
		cmd.Stdout, cmd.Stderr = logf, logf
	}
	if err := cmd.Start(); err != nil {
		if closeIPv6Guard != nil {
			closeIPv6Guard()
		}
		if logf != nil {
			logf.Close()
		}
		return errors.New("启动分流内核失败：" + err.Error())
	}
	if c.job != 0 {
		if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
			_ = windows.AssignProcessToJobObject(c.job, h)
			windows.CloseHandle(h)
		}
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		if closeIPv6Guard != nil {
			closeIPv6Guard()
		}
		if logf != nil {
			logf.Close()
		}
		close(exited)
	}()
	c.cmd, c.exited, c.config = cmd, exited, cfg
	c.ipv6GuardPath, c.ipv6Overlay = zeroTierPath, ipv6Overlay
	c.audit, c.auditGateway = logf, gateway

	deferDNS := o.WindowsDNS && waitForExit && (c.dnsWaitRoute != c.ifRoute || c.dnsWaitUntil.IsZero() || time.Now().Before(c.dnsWaitUntil))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = meshcorecheck.WaitReady(ctx, c.running, func() error {
		if fatal := meshcorecheck.SessionFailure(filepath.Join(coreHome(), "core.log")); fatal != "" {
			return errors.New(fatal)
		}
		return nil
	}, func(ctx context.Context) error { return c.probeReady(ctx, o.WindowsDNS && !deferDNS) }, 250*time.Millisecond)
	if err != nil {
		return c.startFailure(err)
	}
	if deferDNS {
		if c.dnsWaitRoute != c.ifRoute || c.dnsWaitUntil.IsZero() {
			c.dnsWaitRoute, c.dnsWaitUntil = c.ifRoute, time.Now().Add(exitDNSWait)
		}
		if err := c.ready(true); err != nil {
			return c.dnsStartupResult(err)
		}
		if !c.running() {
			return c.startFailure(errors.New("分流内核在 DNS 就绪探测期间退出"))
		}
	}
	c.dnsWaitUntil = time.Time{}
	watchLog("分流内核管理接口、XTMesh 网卡及所需 DNS 已就绪（" + o.Mode + "）")
	return nil
}

func (c *coreRunner) dnsStartupResult(err error) error {
	if errors.Is(err, errCoreDNS) && c.running() {
		if time.Now().Before(c.dnsWaitUntil) {
			return meshagent.ErrExitPending
		}
		err = fmt.Errorf("等待出口转发与加密 DNS 就绪超时：%w", err)
	}
	return c.startFailure(err)
}

func (c *coreRunner) probeReady(ctx context.Context, managedDNS bool) error {
	if err := meshcorecheck.ProbeController(ctx, coreController, c.secret); err != nil {
		return err
	}
	luid, err := readyTUN(c.fakeIPRange)
	if err != nil {
		return err
	}
	if c.onTUNReady != nil {
		if err = c.onTUNReady(luid); err != nil {
			return err
		}
	}
	if managedDNS {
		if err := c.probeForward(ctx); err != nil {
			return fmt.Errorf("%w：%w", errCoreDNS, err)
		}
		remaining := meshdns.ProbeTimeout
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < remaining {
			remaining = time.Until(deadline)
		}
		if remaining <= 0 {
			return context.DeadlineExceeded
		}
		if err := meshdns.Probe(c.dnsPeer()+":53", remaining); err != nil {
			return fmt.Errorf("%w：%w", errCoreDNS, err)
		}
	}
	return ctx.Err()
}

// A regional resolver may be on the overlay even while WAN forwarding is
// unavailable. Check the selected adapter's own IPv4 path before accepting DNS.
func (c *coreRunner) probeForward(ctx context.Context) error {
	if time.Since(c.forwardChecked) < 15*time.Second {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	dialer := boundDialer(c.forwardIndex)
	results := make(chan error, 2)
	for _, endpoint := range []string{"1.1.1.1:443", "8.8.8.8:443"} {
		go func() {
			conn, err := dialer.DialContext(ctx, "tcp4", endpoint)
			if err == nil {
				_ = conn.Close()
			}
			results <- err
		}()
	}
	for range 2 {
		if <-results == nil {
			c.forwardChecked = time.Now()
			return nil
		}
	}
	return errors.New("所选出口尚未转发公网连接")
}

func (c *coreRunner) ready(managedDNS bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return c.probeReady(ctx, managedDNS)
}

func (c *coreRunner) startFailure(reason error) error {
	detail := "内核尚未启动；本次失败发生在启动前，旧会话日志未附加"
	if c.pid() != 0 {
		detail = meshcorecheck.SessionTail(filepath.Join(coreHome(), "core.log"))
	}
	if c.secret != "" {
		detail = strings.ReplaceAll(detail, c.secret, "[redacted]")
	}
	message := fmt.Sprintf("XT组网助手 %s，时间 %s，内核 PID %d，目标出口 %s：%v\n最近一次启动日志：\n%s", AppVersion, time.Now().Format(time.RFC3339), c.pid(), c.ifRoute[0], reason, detail)
	_ = os.MkdirAll(coreHome(), 0700)
	_ = os.WriteFile(filepath.Join(coreHome(), "startup-error.txt"), []byte(message), 0600)
	watchLog(message)
	return errors.New(message)
}

func (c *coreRunner) pid() int {
	if c.cmd != nil && c.cmd.Process != nil {
		return c.cmd.Process.Pid
	}
	return 0
}

func (c *coreRunner) controllerReady() bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return meshcorecheck.ProbeController(ctx, coreController, c.secret) == nil
}

// stop 停内核并撤掉出口网卡上的默认路由。
func (c *coreRunner) stop() {
	if c.running() {
		watchLog("分流内核已停止")
	}
	if err := c.stopProcess(); err != nil {
		watchLog(err.Error())
		return
	}
	_ = c.setIfaceRoute("", 0)
}

func (c *coreRunner) stopProcess() error {
	if c.running() {
		if err := c.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("结束旧分流内核 PID %d 失败：%w", c.cmd.Process.Pid, err)
		}
		select {
		case <-c.exited:
		case <-time.After(5 * time.Second):
			return fmt.Errorf("旧分流内核 PID %d 尚未退出，拒绝重复启动", c.cmd.Process.Pid)
		}
	}
	c.cmd, c.config, c.audit = nil, nil, nil
	c.ipv6GuardPath = ""
	return nil
}

// setIfaceRoute 在出口所在的 ZeroTier 网卡上加一条高跃点默认路由，供内核绑定该网卡出站；
// gateway 为空表示撤掉。
func (c *coreRunner) setIfaceRoute(gateway string, ifIndex int) error {
	want := [2]string{gateway, fmt.Sprint(ifIndex)}
	if gateway == "" {
		want = [2]string{}
	}
	if want == c.ifRoute {
		// 记录里有，但休眠唤醒、网卡重置后系统可能已经删掉了：查一下，没了就重加
		table, _ := runRouteTable()
		if gateway == "" || strings.TrimSpace(table) == "" || meshroute.HasRoute(table, "0.0.0.0", "0.0.0.0", gateway) {
			return nil
		}
		watchLog("出口网卡路由被系统清掉了（多半是休眠唤醒或网卡重置），重新添加")
	}
	if c.ifRoute[0] != "" {
		_, _ = runRoute("delete", "0.0.0.0", "mask", "0.0.0.0", c.ifRoute[0])
	}
	c.ifRoute = [2]string{}
	_ = os.Remove(ifRoutePath())
	if gateway == "" {
		return nil
	}
	_, _ = runRoute("delete", "0.0.0.0", "mask", "0.0.0.0", gateway)
	if out, err := runRoute("add", "0.0.0.0", "mask", "0.0.0.0", gateway, "metric", coreIfaceMetric, "if", want[1]); err != nil {
		return errors.New("给出口网卡加路由失败：" + strings.TrimSpace(out))
	}
	c.ifRoute = want
	// 记下来，后台异常退出后下次启动或卸载时能撤掉
	_ = os.MkdirAll(dataDir(), 0700)
	_ = os.WriteFile(ifRoutePath(), []byte(gateway), 0600)
	return nil
}

// clearIfaceRoute 撤掉上次留下的出口网卡默认路由，并结束可能残留的内核进程。
func clearIfaceRoute() {
	if err := reapOrphanedCore(); err != nil {
		watchLog(err.Error())
	}
	if b, err := os.ReadFile(ifRoutePath()); err == nil {
		if gw := strings.TrimSpace(string(b)); gw != "" {
			_, _ = runRoute("delete", "0.0.0.0", "mask", "0.0.0.0", gw)
		}
		_ = os.Remove(ifRoutePath())
	}
}

func runRouteTable() (string, error) {
	return winsys.RunHidden(8*time.Second, "route", "print", "-4")
}

func coreExe() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "core", coreExeName)
}

// prepareCoreHome 把安装目录里的地理数据复制到内核工作目录（内核会在工作目录读写缓存）。
func prepareCoreHome() error {
	if _, err := os.Stat(coreExe()); err != nil {
		return errors.New("找不到分流内核，请重新安装 XT组网助手")
	}
	if err := os.MkdirAll(coreHome(), 0700); err != nil {
		return err
	}
	src := filepath.Dir(coreExe())
	for _, f := range []string{"Country.mmdb", "geosite.dat"} {
		s, err := os.Stat(filepath.Join(src, f))
		if err != nil {
			return errors.New("缺少分流数据 " + f + "，请重新安装 XT组网助手")
		}
		if d, err := os.Stat(filepath.Join(coreHome(), f)); err == nil && d.Size() == s.Size() && !d.ModTime().Before(s.ModTime()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(coreHome(), f), b, 0600); err != nil {
			return err
		}
	}
	// 安装包里带的规则集只在第一次用；之后内核每天从本站镜像更新，不再覆盖
	_ = os.MkdirAll(filepath.Join(coreHome(), "ruleset"), 0700)
	for _, rs := range meshrule.RuleSets {
		dst := filepath.Join(coreHome(), "ruleset", rs.Name+".yaml")
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(src, "ruleset", rs.Name+".txt")); err == nil {
			_ = os.WriteFile(dst, b, 0600)
		}
	}
	return nil
}

// otherTunRunning 用户自己的 Clash 等开着时两边会抢路由，提前提示。
func otherTunRunning() string {
	out, _ := winsys.RunHidden(6*time.Second, "tasklist", "/FO", "CSV", "/NH")
	running := map[string]bool{}
	for _, ln := range strings.Split(strings.ToLower(out), "\n") {
		if f := strings.SplitN(strings.TrimSpace(ln), ",", 2); len(f) > 0 {
			running[strings.Trim(f[0], `"`)] = true
		}
	}
	for _, name := range []string{"verge-mihomo.exe", "clash-verge.exe", "mihomo.exe", "clash.exe", "clash-meta.exe", "sing-box.exe", "v2rayn.exe"} {
		if running[name] {
			return strings.TrimSuffix(name, ".exe")
		}
	}
	return ""
}

func (c *coreRunner) dnsPeer() string { ip, _ := meshtunaddr.DNSPeer(c.fakeIPRange); return ip }
