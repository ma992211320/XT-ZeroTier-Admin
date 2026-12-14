package meshdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshclash"
	"pinming-remote/internal/meshguard"
	"pinming-remote/internal/meshrule"
)

type clashStatus struct {
	Owner         string         `json:"owner"`
	State         string         `json:"state"`
	Detail        string         `json:"detail"`
	UpdatedAt     string         `json:"updatedAt"`
	Failures      int            `json:"failures"`
	Successes     int            `json:"successes"`
	CorePID       uint32         `json:"corePID,omitempty"`
	Attempts      []clashAttempt `json:"attempts,omitempty"`
	FallbackReady bool           `json:"fallbackReady"`
	FallbackError string         `json:"fallbackError,omitempty"`
}
type localClash struct {
	client         *meshclash.Client
	config         meshclash.Config
	path, corePath string
}

func clashJournalPath() string { return filepath.Join(dataDir(), "clash-recovery.json") }
func clashConfigPaths() []string {
	root := os.Getenv("APPDATA")
	var result []string
	for _, dir := range []string{"io.github.clash-verge-rev.clash-verge-rev", "io.github.clash-verge.clash-verge", "clash-verge", "io.github.clash-verge-rev.clash-verge-rev.dev"} {
		for _, file := range []string{"clash-verge.yaml", "config.yaml"} {
			result = append(result, filepath.Join(root, dir, file))
		}
	}
	return result
}
func clashCorePath() string { return clashRunningProcess().Path }
func discoverClash(corePath string, j meshclash.Journal) (*localClash, error) {
	process := clashRunningProcess()
	if !strings.EqualFold(process.Path, corePath) {
		return nil, fmt.Errorf("Clash 内核已变化，等待下一轮发现")
	}
	c, _, err := discoverClashDetailed(process, j)
	return c, err
}

const internetSettings = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func readSystemProxy() (meshclash.ProxyState, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE)
	if err != nil {
		return meshclash.ProxyState{}, err
	}
	defer k.Close()
	var s meshclash.ProxyState
	enabled, _, e := k.GetIntegerValue("ProxyEnable")
	if e != nil && e != registry.ErrNotExist {
		return s, e
	}
	s.Enabled = enabled != 0
	s.Server, _, e = k.GetStringValue("ProxyServer")
	if e != nil && e != registry.ErrNotExist {
		return s, e
	}
	s.PAC, _, e = k.GetStringValue("AutoConfigURL")
	if e != nil && e != registry.ErrNotExist {
		return s, e
	}
	return s, nil
}
func proxyUsesClash(s meshclash.ProxyState, port int) bool {
	if !s.Enabled {
		return false
	}
	expected := fmt.Sprintf("127.0.0.1:%d", port)
	alternate := fmt.Sprintf("localhost:%d", port)
	for _, entry := range strings.Split(s.Server, ";") {
		value := strings.TrimSpace(entry)
		if _, rest, ok := strings.Cut(value, "="); ok {
			value = rest
		}
		if value != expected && value != alternate {
			return false
		}
	}
	return s.Server != ""
}
func setProxyEnabled(value bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	var n uint32
	if value {
		n = 1
	}
	if err = k.SetDWordValue("ProxyEnable", n); err != nil {
		return err
	}
	actual, _, verifyErr := k.GetIntegerValue("ProxyEnable")
	if verifyErr != nil {
		return verifyErr
	}
	if actual != uint64(n) {
		return fmt.Errorf("系统代理开关写入后校验失败")
	}
	// Notify WinINet clients. Applications caching proxies may need a restart.
	proc := windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")
	for _, option := range []uintptr{39, 37} {
		proc.Call(0, option, 0, 0)
	}
	return nil
}
func (p *winPlatform) saveClashStatus(owner, state, detail string) {
	writeJSON(filepath.Join(dataDir(), "clash-status.json"), clashStatus{Owner: owner, State: state, Detail: detail, UpdatedAt: time.Now().UTC().Format(time.RFC3339), Failures: p.clashMonitor.Failures, Successes: p.clashMonitor.Successes, CorePID: p.clashPID, Attempts: p.clashAttempts, FallbackReady: p.fallbackReady, FallbackError: p.fallbackError})
}
func (a *App) ClashCoordinationStatus() clashStatus {
	var st clashStatus
	if raw, err := os.ReadFile(filepath.Join(dataDir(), "clash-status.json")); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}
func (a *App) SaveClashCoordination(enabled bool) string {
	st := loadRuleSettings()
	raw, err := os.ReadFile(rulesPath())
	if err == nil {
		if json.Unmarshal(raw, &st) != nil {
			return "设置文件损坏，未修改 Clash 协同"
		}
	} else if !os.IsNotExist(err) {
		return err.Error()
	}
	st.DisableClashCoordination = !enabled
	if err = saveRuleSettings(st); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}
func (p *winPlatform) restoreClash(c *localClash, j meshclash.Journal) error {
	if j.Version == 0 {
		return nil
	}
	if !strings.EqualFold(j.CorePath, c.corePath) || !sameClashSource(j.ConfigPath, c.path) {
		return fmt.Errorf("Clash 实例与恢复记录不一致，保留记录")
	}
	j.Phase = "restoring"
	if err := meshclash.Save(clashJournalPath(), j); err != nil {
		return err
	}
	if j.Tun {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		currentConfig, readErr := c.client.Config(ctx)
		cancel()
		if readErr != nil {
			return readErr
		}
		c.config = currentConfig
	}
	if j.Tun && !*c.config.Tun.Enable {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := c.client.SetTUN(ctx, true)
		cancel()
		if err != nil {
			return err
		}
	}
	current, err := readSystemProxy()
	if err != nil {
		return err
	}
	if j.Proxy.Enabled && !current.Enabled && current.Server == j.Proxy.Server && current.PAC == j.Proxy.PAC {
		if err = setProxyEnabled(true); err != nil {
			return err
		}
	}
	if err = os.Remove(clashJournalPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
func (p *winPlatform) delegateClash(c *localClash, settings meshrule.Settings) error {
	p.StopCore()
	if _, err := p.SetGlobal(nil, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	// Install app-only rules first. DNS blocks must be removed before the foreign
	// core can perform its independent health check. Unconnected apps stay blocked.
	var luid uint64
	if *c.config.Tun.Enable {
		if iface, err := net.InterfaceByName(c.config.Tun.Device); err == nil {
			luid, _ = meshguard.InterfaceLUID(iface.Index)
		}
	}
	rules, err := meshguard.PlanApplications(settings.Applications, luid)
	if err != nil {
		return err
	}
	if err = meshguard.Apply(rules); err != nil {
		return err
	}
	p.guardSignature = nil
	if err = syncDNSProtection(false); err != nil {
		return err
	}
	saveProtectionStatus(protectionStatus{DNSRequested: dnsProtectionEnabled(settings), Owner: "clash", Enabled: len(settings.Applications) > 0, Armed: len(settings.Applications) > 0, Applications: settings.Applications, UpdatedAt: time.Now().UTC().Format(time.RFC3339)})
	return nil
}

// syncClash runs before XT DNS setup, so a stale TUN recovery entry can never
// prevent arbitration. A handled round leaves all routing with Clash.
func (p *winPlatform) syncClash() (handled bool, err error) {
	settings, err := desiredProtectionSettings()
	if err != nil {
		return true, err
	}
	process := clashRunningProcess()
	corePath := process.Path
	p.clashPID = process.PID
	p.clashAttempts = nil
	p.clashBypassPath = corePath
	p.claudeProxyConflict = false
	if meshrule.ProtectsClaude(settings.Applications) {
		p.clashBypassPath = ""
		p.clashSafe, p.clashTakeover = false, false
		proxy, proxyErr := readSystemProxy()
		if proxyErr == nil && !proxy.Enabled && proxy.PAC == "" && corePath == "" {
			p.clashSafe = true
			p.saveClashStatus("xt", "application-protection", "Claude 应用保护使用 XT 所选出口")
			return false, nil
		}
		p.claudeProxyConflict = true
		p.markDNSOffline()
		if guardErr := p.applyProtection(settings, 0, netip.Addr{}); guardErr != nil {
			return true, guardErr
		}
		p.saveClashStatus("xt", "application-protection", "Claude 应用保护已阻断代理冲突")
		return true, fmt.Errorf("Claude 应用保护需要 XT 所选出口，请先退出 Clash 并关闭 Windows 系统代理或自动配置脚本")
	}
	j, err := meshclash.Load(clashJournalPath())
	if err != nil {
		return true, err
	}
	if corePath == "" {
		p.clashTakeover = j.Version != 0
		p.clashSafe = true
		p.saveClashStatus("xt", "absent", "Clash 内核未运行，XT 管理所选出口；已有交接恢复记录保留，待 Clash 返回处理")
		return false, nil
	}
	c, attempts, err := discoverClashDetailed(process, j)
	p.clashAttempts = attempts
	if err != nil {
		external, observeErr := observeClashOwner(process)
		if observeErr != nil {
			return true, observeErr
		}
		if *external.config.Tun.Enable || external.config.ProxyPort() > 0 {
			if err = p.delegateClash(external, settings); err != nil {
				return true, err
			}
			healthy := false
			if external.config.ProxyPort() > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
				healthy = meshclash.Probe(ctx, external.config.ProxyPort())
				cancel()
			}
			detail := "Clash 管理接口未确认，XT 已恢复自身 DNS / 路由并让路；接口探测详情见启动诊断。无法自动关闭其 TUN，请恢复接口或手动关闭 Clash TUN 后由 XT 接手"
			if healthy {
				detail = "Clash 的实际代理链路可用，XT 已让路；管理接口暂不可用，自动故障接手受限，详情见启动诊断"
			}
			p.clashTakeover = false
			p.clashSafe = false
			p.saveClashStatus("clash", "limited-control", detail)
			p.WriteStatus(meshagent.Status{Active: healthy, Mode: "clash", Label: "Clash Verge（控制受限）", Gateway: external.config.Tun.Device, Error: detail, Protected: len(settings.Applications) > 0})
			return true, nil
		}
		// An idle process must never block XT. No foreign TUN or owned system proxy
		// is active, so there is nothing to stop before applying XT's own policy.
		p.clashTakeover = j.Version != 0
		p.clashSafe = true
		p.saveClashStatus("xt", "controller-unavailable-idle", "Clash 管理接口不可用，但未发现活动的 Clash TUN / 系统代理，XT 继续启动；原恢复记录保留")
		return false, nil
	}
	defer c.client.HTTP.CloseIdleConnections()
	proxy, err := readSystemProxy()
	if err != nil {
		return true, err
	}
	proxyActive := proxyUsesClash(proxy, c.config.ProxyPort())
	if settings.DisableClashCoordination {
		if j.Version != 0 {
			if err = p.delegateClash(c, settings); err != nil {
				return true, err
			}
			if err = p.restoreClash(c, j); err != nil {
				return true, err
			}
		}
		p.clashTakeover = false
		external, e := observeClashOwner(process)
		if e != nil {
			return true, e
		}
		if *external.config.Tun.Enable || external.config.ProxyPort() > 0 {
			if e = p.delegateClash(external, settings); e != nil {
				return true, e
			}
			detail := "自动故障接手已关闭；Clash 仍启用 TUN / 系统代理，XT 已让路"
			p.saveClashStatus("clash", "disabled-yield", detail)
			p.WriteStatus(meshagent.Status{Mode: "clash", Label: "Clash Verge", Error: detail})
			return true, nil
		}
		p.clashSafe = true
		p.saveClashStatus("xt", "disabled", "自动协调已关闭，未发现 Clash 接管，XT 继续启动")
		return false, nil
	}
	if j.Version == 0 && !*c.config.Tun.Enable && !proxyActive {
		p.clashSafe = true
		p.clashTakeover = false
		p.clashMonitor = meshclash.Monitor{}
		p.saveClashStatus("xt", "inactive", "Clash 内核存在，但 TUN 和指向 Clash 的系统代理均未开启，XT 继续管理")
		return false, nil
	}
	if j.Version != 0 && (!strings.EqualFold(j.CorePath, corePath) || !sameClashSource(j.ConfigPath, c.path)) {
		return true, fmt.Errorf("Clash 实例变化，不能自动使用另一实例的恢复记录")
	}
	p.clashTakeover = j.Version != 0 && j.Phase != "restoring"
	// Start in Clash priority. Existing XT routes/filters must not taint this probe.
	if !p.clashTakeover || *c.config.Tun.Enable {
		if err = p.delegateClash(c, settings); err != nil {
			return true, err
		}
	}
	if c.config.ProxyPort() == 0 {
		detail := "已连接 Clash 管理接口，但未开启 HTTP / mixed 代理端口；XT 已让路，无法进行独立的代理连通性检测，未判为网络失败"
		if err = p.delegateClash(c, settings); err != nil {
			return true, err
		}
		p.saveClashStatus("clash", "health-unknown", detail)
		p.WriteStatus(meshagent.Status{Mode: "clash", Label: "Clash Verge", Error: detail})
		return true, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	healthy := meshclash.Probe(ctx, c.config.ProxyPort())
	cancel()
	owner := p.clashMonitor.Observe(healthy, p.clashTakeover)
	if owner == "clash" {
		if p.clashTakeover || j.Phase == "restoring" {
			// Stop XT before enabling the other TUN. App-only guards keep unconnected
			// protected processes blocked through the transition.
			if err = p.delegateClash(c, settings); err != nil {
				return true, err
			}
			if err = p.restoreClash(c, j); err != nil {
				return true, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			c.config, err = c.client.Config(ctx)
			cancel()
			if err != nil {
				return true, err
			}
			if err = p.delegateClash(c, settings); err != nil {
				return true, err
			}
		}
		p.clashTakeover = false
		p.clashSafe = true
		detail := "Clash 优先：代理链路实际 HTTPS 检测通过，XT 已让出 TUN / 系统 DNS；DNS 防泄漏由 Clash 自身配置决定"
		if !healthy {
			detail = "Clash 链路检测失败，等待连续 3 次失败后由 XT 接手"
		}
		if p.agent != nil && healthy {
			warmErr := p.agent.WarmRoutes(false)
			p.fallbackReady = warmErr == nil && p.agent.FallbackConfigured()
			p.fallbackError = ""
			if warmErr == nil && !p.fallbackReady {
				p.fallbackError = "尚未选择有效 XT 备用出口"
				detail += "；尚未选择 XT 备用出口"
			}
			if warmErr != nil {
				p.fallbackError = warmErr.Error()
				detail += "；XT 备用配置尚未就绪"
			}
		}
		p.saveClashStatus("clash", "delegated", detail)
		p.WriteStatus(meshagent.Status{Active: healthy, Mode: "clash", Label: "Clash Verge", Gateway: fmt.Sprintf("127.0.0.1:%d", c.config.ProxyPort()), Since: time.Now().UTC().Format(time.RFC3339), Error: detail, Protected: len(settings.Applications) > 0})
		return true, nil
	}

	if p.clashTakeover && j.Version != 0 && j.Phase == "standby" && p.core.running() {
		return false, nil
	}
	if j.Version == 0 && time.Now().Before(p.clashRetryAfter) {
		detail := "XT 上次接手失败，已恢复 Clash；等待稍后重试，详见接手诊断"
		p.saveClashStatus("clash", "retry-wait", detail)
		p.WriteStatus(meshagent.Status{Mode: "clash", Label: "Clash Verge", Error: detail})
		return true, nil
	}
	var prepared meshagent.Route
	failure := meshclash.RunTakeover(meshclash.TakeoverTransaction{
		AlreadyPaused: j.Version != 0,
		Prepare: func() error {
			if p.agent == nil {
				return fmt.Errorf("后台出口管理器未初始化")
			}
			var e error
			prepared, e = p.agent.PrepareFallback()
			p.fallbackReady = e == nil
			p.fallbackError = ""
			if e != nil {
				p.fallbackError = e.Error()
			}
			return e
		},
		Pause: func() error {
			p.clashActivating = true
			p.pendingHandoffStatus = nil
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			fresh, e := c.client.Config(ctx)
			cancel()
			if e != nil {
				return e
			}
			c.config = fresh
			proxy, e = readSystemProxy()
			if e != nil {
				return e
			}
			proxyActive = proxyUsesClash(proxy, c.config.ProxyPort())
			p.saveClashStatus("transition", "preparing", "XT 备用配置已准备，正在切换并验证内核、DNS 和 HTTPS；此时尚未确认接手成功")
			if j.Version == 0 {
				if proxy.PAC != "" || (proxy.Enabled && !proxyActive) {
					return fmt.Errorf("存在其他系统代理或 PAC，未改写；请先关闭其他代理设置")
				}
				j = meshclash.Journal{Version: 1, ConfigPath: c.path, CorePath: corePath, Tun: *c.config.Tun.Enable, Proxy: proxy, Phase: "taking"}
				if err = meshclash.Save(clashJournalPath(), j); err != nil {
					return err
				}
			}
			if *c.config.Tun.Enable {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err = c.client.SetTUN(ctx, false)
				cancel()
				if err != nil {
					return err
				}
			}
			if proxyActive {
				if err = setProxyEnabled(false); err != nil {
					return err
				}
			}
			// Confirm the foreign interface is no longer up; the two route owners never
			// start TUNs simultaneously just because PATCH returned successfully.
			if *c.config.Tun.Enable {
				deadline := time.Now().Add(3 * time.Second)
				for {
					iface, e := net.InterfaceByName(c.config.Tun.Device)
					if e != nil || iface.Flags&net.FlagUp == 0 {
						break
					}
					if time.Now().After(deadline) {
						return fmt.Errorf("等待 Clash TUN 退出，XT 尚未创建 TUN")
					}
					time.Sleep(100 * time.Millisecond)
				}
			}

			p.clashTakeover = true
			p.clashSafe = true
			return nil
		},
		Activate: func() error {
			if e := p.syncProtection(); e != nil {
				return e
			}
			return p.agent.ActivatePrepared(prepared)
		},
		Verify: func() error {
			if !p.core.running() {
				return fmt.Errorf("XT 内核未运行")
			}
			if p.pendingHandoffStatus == nil || !p.pendingHandoffStatus.Active {
				return fmt.Errorf("XT 出口未生效")
			}
			if dnsProtectionEnabled(settings) && !(&App{}).ApplicationProtectionStatus().DNSReady {
				return fmt.Errorf("XT DNS 尚未就绪")
			}
			idx := ifIndexFor(prepared.Gateway)
			if idx == 0 {
				return fmt.Errorf("找不到准备的出口网卡")
			}
			client := exitClient(idx, *p.pendingHandoffStatus)
			defer client.CloseIdleConnections()
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			if !meshclash.ProbeClient(ctx, client, meshclash.ProbeURLs) {
				return fmt.Errorf("经 XT 所选出口的 HTTPS 实测失败")
			}
			return nil
		},
		Commit: func() error {
			j.Phase = "standby"
			if e := meshclash.Save(clashJournalPath(), j); e != nil {
				return e
			}
			p.clashActivating = false
			if p.pendingHandoffStatus != nil {
				p.WriteStatus(*p.pendingHandoffStatus)
				p.pendingHandoffStatus = nil
			}
			p.saveClashStatus("xt", "takeover", "XT 已接手：出口、所需 DNS 及经所选出口的 HTTPS 均已验证；Clash 连续两轮恢复后交还")
			return nil
		},
		Rollback: func() error { return p.rollbackClash(c, j, settings) },
	})
	if failure != nil {
		p.clashActivating = false
		p.pendingHandoffStatus = nil
		p.clashRetryAfter = time.Now().Add(30 * time.Second)
		var detail *meshclash.TakeoverError
		if errors.As(failure, &detail) && detail.Recovery != nil {
			p.saveClashStatus("unknown", "rollback-failed", failure.Error())
			return true, failure
		}
		p.clashTakeover = false
		p.fallbackReady = false
		p.fallbackError = failure.Error()
		message := failure.Error() + "；Clash 原配置已保留或恢复，XT 未接手"
		p.saveClashStatus("clash", "takeover-failed", message)
		p.WriteStatus(meshagent.Status{Mode: "clash", Label: "Clash Verge", Error: message, Protected: len(settings.Applications) > 0})
		return true, nil
	}
	return true, nil

}

// Recovery is also used by explicit --clear. It never launches or kills Clash.
func restoreClashForRecovery() error {
	j, err := meshclash.Load(clashJournalPath())
	if err != nil || j.Version == 0 {
		return err
	}
	corePath := clashCorePath()
	if corePath == "" {
		watchLog("Clash 未运行：已保留交接恢复记录，不重新启用不可用代理；以后打开 Clash 后可继续恢复")
		return nil
	}
	c, err := discoverClash(corePath, j)
	if err != nil {
		return err
	}
	defer c.client.HTTP.CloseIdleConnections()
	return (&winPlatform{}).restoreClash(c, j)
}

// Observed endpoints are reverified against the current core's PID on every
// connection; they need no persisted controller secret or guessed config file.
func sameClashSource(a, b string) bool {
	return strings.EqualFold(a, b) || strings.HasPrefix(a, "@observed-") || strings.HasPrefix(b, "@observed-") || a == "@process" || b == "@process"
}

func (p *winPlatform) rollbackClash(c *localClash, j meshclash.Journal, settings meshrule.Settings) error {
	p.clashActivating = false
	p.pendingHandoffStatus = nil
	if e := p.delegateClash(c, settings); e != nil {
		return e
	}
	if e := p.restoreClash(c, j); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	config, e := c.client.Config(ctx)
	cancel()
	if e != nil {
		return e
	}
	c.config = config
	if e = p.delegateClash(c, settings); e != nil {
		return e
	}
	p.clashTakeover = false
	return nil
}
func (p *winPlatform) checkTakeoverAfterRound() {
	if !p.clashTakeover {
		return
	}
	st := loadStatus()
	desired := loadRuleSettings()
	protection := (&App{}).ApplicationProtectionStatus()
	if p.core.running() && st.Active && (!dnsProtectionEnabled(desired) || protection.DNSReady) {
		return
	}
	j, e := meshclash.Load(clashJournalPath())
	if e != nil || j.Version == 0 {
		return
	}
	core := clashCorePath()
	if core == "" {
		return
	}
	c, e := discoverClash(core, j)
	if e != nil {
		p.saveClashStatus("unknown", "rollback-pending", "XT 尚未就绪且 Clash 控制接口不可用，恢复记录保留")
		return
	}
	defer c.client.HTTP.CloseIdleConnections()
	if e = p.rollbackClash(c, j, desired); e != nil {
		p.saveClashStatus("unknown", "rollback-failed", e.Error())
		return
	}
	p.clashRetryAfter = time.Now().Add(30 * time.Second)
	message := "XT 出口失效，已恢复 Clash 原 TUN / 系统代理；" + st.Error
	p.saveClashStatus("clash", "takeover-failed", message)
	p.WriteStatus(meshagent.Status{Mode: "clash", Label: "Clash Verge", Error: message})
}
