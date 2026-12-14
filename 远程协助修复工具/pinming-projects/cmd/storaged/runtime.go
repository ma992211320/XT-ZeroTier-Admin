package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"pinming-projects/internal/cloudio"
	"pinming-projects/internal/guard"
	"pinming-projects/internal/license"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

// 防火墙规则名。卸载脚本按这个名字清理。
const (
	fwRuleAPI       = "PinmingProjects 项目库服务"
	fwRuleDiscovery = "PinmingProjects 自动发现"
)

// Runtime 把数据层、服务、后台维护任务串起来。
type Runtime struct {
	bs  *Bootstrap
	st  *store.Store
	srv *srv.Server

	stop          chan struct{}
	syncMu        sync.Mutex
	fwRemote      string // 上次放行的来源，局域网开关变了要重设
	fwReady       bool
	licensePaused atomic.Bool

	aclSyncMu sync.Mutex
	aclSoonMu sync.Mutex
	aclSoon   *time.Timer
	aclAgain  atomic.Bool

	cloudBudget  *cloudio.Budget
	cloud        cloudSync
	scanCloud    scanCloudWorker
	mirrorStatus mirrorProgressWriter

	updMu   sync.Mutex
	updNote string // 远程更新的结果，报给网站显示
	// projHashWeb 网站存着的项目清单摘要
	projHashWeb           string
	updBusy               bool
	startupRepairs        []string
	startupReportsEnabled bool
}

// NewRuntime 打开项目库并建好服务实例（还没开始监听）。
func NewRuntime(bs *Bootstrap) (*Runtime, error) {
	if bs.Root == "" {
		return nil, fmt.Errorf("还没设置项目库目录，请先运行储存端设置向导")
	}
	st, repairs, err := openStorageWithRepair(bs.Root)
	if err != nil {
		return nil, err
	}
	budget := new(cloudio.Budget)
	s := srv.New(srv.Config{OnForeground: budget.BeginForeground, OnTransfer: budget.BeginTransfer, Store: st, Version: AppVersion, AdminToken: bs.AdminToken, ScanChangeCheck: func(id string) error { return scanCloudChangeCheck(st.Root(), id) }})
	rt := &Runtime{cloudBudget: budget, bs: bs, st: st, srv: s, stop: make(chan struct{}), startupRepairs: repairs}
	// 把网站地址缓存到引导配置；下次数据库打不开时，上报不必读库。
	if base := st.Settings().PanelBase; base != bs.PanelBase {
		bs.PanelBase = base
		if err := saveBootstrap(bs); err != nil {
			log.Printf("缓存故障上报网站地址失败: %v", err)
		}
	}
	s.SetOnAclChanged(func() { rt.requestAclSync() })
	s.SetOnNetworkChanged(rt.syncNetwork)
	s.SetCloudArchive(rt.cloudArchive)
	return rt, nil
}

func (rt *Runtime) mirrorContext(ctx context.Context) context.Context {
	return cloudio.WithBudget(ctx, rt.cloudBudget)
}

// Start 起监听、放行防火墙、启动后台维护。
func (rt *Runtime) Start() error {
	if err := rt.ensureLicense(); err != nil {
		return &startupError{stage: "license", err: err}
	}
	rt.srv.SyncOwner()
	binds, remote := rt.desiredNetwork()
	if winsys.PreferredListenIP() == "" {
		log.Println("没有检测到 ZeroTier 网卡地址，暂时只在本机回环和局域网上服务；" +
			"拿到虚拟网 IP 后会自动加上")
	}

	if err := rt.srv.Start(binds, rt.bs.APIPort, rt.bs.DiscoveryPort); err != nil {
		return &startupError{stage: "listen", err: err}
	}
	rt.ensureFirewall(remote)
	go rt.scanCloudLoop()
	go rt.maintain()
	go rt.aclWaitLoop()
	rt.probeAudit()

	log.Printf("项目管理储存端 %s 已启动", AppVersion)
	log.Printf("  项目库: %s", rt.st.Root())
	log.Printf("  监听:   %v 端口 %d", rt.srv.ListenAddrs(), rt.bs.APIPort)
	return nil
}

// lanIPs 局域网直连开着时要监听的本机局域网地址。
func (rt *Runtime) lanIPs() []string {
	if !rt.st.Settings().LANDirectOn() {
		return nil
	}
	var out []string
	for _, a := range winsys.LANAddrs() {
		out = append(out, a.IP.String())
	}
	return out
}

func (rt *Runtime) desiredNetwork() ([]string, string) {
	zt := winsys.ZeroTierAddrs()
	lan := rt.lanIPs()
	return bindAddrs(zt, lan), firewallRemote(zt, len(lan) > 0)
}

// probeAudit 启动时确认审计目录可写。成功则记一条 service-start。
func (rt *Runtime) probeAudit() {
	if err := rt.st.ProbeAudit(); err != nil {
		log.Printf("审计目录不可写: %v", err)
		return
	}
	rt.st.Audit(store.AuditEntry{
		Who:    "储存端",
		Action: "service-start",
		Target: rt.st.Root(),
	})
	if e := rt.st.LastAuditError(); e != "" {
		log.Printf("审计启动记录写入失败: %s", e)
	}
}

// Stop 停服务。
func (rt *Runtime) Stop() {
	close(rt.stop)
	rt.aclSoonMu.Lock()
	if rt.aclSoon != nil {
		rt.aclSoon.Stop()
	}
	rt.aclSoonMu.Unlock()
	rt.syncMu.Lock()
	rt.srv.Stop()
	rt.syncMu.Unlock()
}

// ensureFirewall 放行服务端口，来源限定 ZeroTier 网段。
//
// 这里必须给出网段：不限来源等于把项目库暴露给这台机器所在的所有网络，
// 包括办公网。拿不到网段时宁可不放行，让用户看到「连不上」也不要静默敞开。
func (rt *Runtime) ensureFirewall(remote string) {
	rt.fwReady = false
	if remote == "" {
		for _, rule := range []string{fwRuleAPI, fwRuleDiscovery} {
			if winsys.FirewallRuleExists(rule) {
				if err := winsys.RemoveFirewallRule(rule); err != nil {
					log.Printf("清理防火墙规则 %s 失败: %v", rule, err)
					return
				}
			}
		}
	} else {
		if err := winsys.EnsureFirewallRule(fwRuleAPI, rt.bs.APIPort, "TCP", remote); err != nil {
			log.Printf("放行 TCP %d 失败（需要管理员）: %v", rt.bs.APIPort, err)
			return
		}
		if err := winsys.EnsureFirewallRule(fwRuleDiscovery, rt.bs.DiscoveryPort, "UDP", remote); err != nil {
			log.Printf("放行 UDP %d 失败: %v", rt.bs.DiscoveryPort, err)
			return
		}
		log.Printf("已放行 TCP %d 和 UDP %d，来源限定 %s", rt.bs.APIPort, rt.bs.DiscoveryPort, remote)
	}
	rt.fwRemote = remote
	rt.fwReady = true
}

// maintain 后台维护：清过期回收站、清僵尸上传会话、刷人名。
// 间隔取 1 小时，这些活儿都不急。
func (rt *Runtime) maintain() {
	rt.runMaintenanceOnce()
	rt.syncNetwork()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	locks := time.NewTicker(time.Minute)
	defer locks.Stop()
	acl := time.NewTicker(15 * time.Second)
	defer acl.Stop()
	rt.requestAclSync()
	for {
		select {
		case <-rt.stop:
			return
		case <-t.C:
			rt.runMaintenanceOnce()
		case <-locks.C:
			if rt.licensePaused.Load() {
				rt.refreshLicense()
			}
			if rt.startupReportsEnabled {
				go flushStartupReports()
			}
			rt.syncNetwork()
			if n := rt.st.PurgeStaleDriveLocks(); n > 0 {
				log.Printf("网盘锁清理: 释放 %d 个超过 15 分钟无心跳的锁", n)
			}
		case <-acl.C:
			rt.runAclSyncOnce()
			go rt.runCloudSyncOnce()
		}
	}
}

// syncNetwork 虚拟网事后分到 IP、局域网地址变了或直连开关变了时调整监听，并补防火墙。
// 只增减变化的地址，正在传的文件不受影响。
func (rt *Runtime) syncNetwork() {
	rt.syncMu.Lock()
	defer rt.syncMu.Unlock()
	if rt.licensePaused.Load() {
		return
	}
	binds, remote := rt.desiredNetwork()
	if !sameAddrSet(binds, rt.srv.ListenAddrs()) {
		if err := rt.srv.SyncListen(binds, rt.bs.APIPort); err != nil {
			log.Printf("调整监听地址失败: %v", err)
		} else {
			log.Printf("监听地址已调整为 %v 端口 %d", rt.srv.ListenAddrs(), rt.bs.APIPort)
		}
	}
	if !rt.fwReady || remote != rt.fwRemote || (remote != "" &&
		(!winsys.FirewallRuleExists(fwRuleAPI) || !winsys.FirewallRuleExists(fwRuleDiscovery))) {
		rt.ensureFirewall(remote)
	}
}

func (rt *Runtime) ensureLicense() error {
	if _, err := license.Check(rt.st.Root(), time.Now()); err == nil {
		return nil
	}
	if err := renewStoredLicense(rt.st.Root(), rt.panelBase()); err != nil {
		return fmt.Errorf("储存端未授权或许可已过期，请打开设置界面登录并激活")
	}
	if _, err := license.Check(rt.st.Root(), time.Now()); err != nil {
		return fmt.Errorf("储存端未授权或许可已过期，请打开设置界面登录并激活")
	}
	return nil
}

func (rt *Runtime) panelBase() string {
	b := rt.st.Settings().PanelBase
	if b == "" {
		return panel.DefaultBase
	}
	return b
}

func (rt *Runtime) refreshLicense() {
	select {
	case <-rt.stop:
		return
	default:
	}
	renewErr := renewStoredLicense(rt.st.Root(), rt.panelBase())
	rt.syncMu.Lock()
	defer rt.syncMu.Unlock()
	select {
	case <-rt.stop:
		return
	default:
	}
	if _, err := license.Check(rt.st.Root(), time.Now()); err != nil {
		if !rt.licensePaused.Swap(true) {
			rt.srv.Stop()
			log.Printf("许可失效，停止监听并等待自动续票: %v", err)
		}
		return
	}
	if renewErr != nil {
		log.Printf("续票失败，继续使用有效的本机许可: %v", renewErr)
	}
	if !rt.licensePaused.Load() {
		return
	}
	binds, _ := rt.desiredNetwork()
	if err := rt.srv.RestartListen(binds, rt.bs.APIPort, rt.bs.DiscoveryPort); err != nil {
		log.Printf("许可已恢复，重新监听失败，稍后自动重试: %v", err)
		return
	}
	rt.licensePaused.Store(false)
	log.Printf("许可已恢复，已自动重新监听 %v 端口 %d", rt.srv.ListenAddrs(), rt.bs.APIPort)
}

func (rt *Runtime) runMaintenanceOnce() {
	rt.refreshLicense()
	rt.srv.SyncOwner()
	st := rt.st.Settings()
	if n := rt.st.PurgeRecycle(st.RecycleDays); n > 0 {
		log.Printf("回收站清理: 删除 %d 个超过 %d 天的条目", n, st.RecycleDays)
	}
	if n := rt.st.PurgeUploads(48); n > 0 {
		log.Printf("上传会话清理: 删除 %d 个 48 小时无进展的会话", n)
	}
	if n, res := rt.srv.SyncPanelNames(5 * time.Second); n > 0 {
		log.Printf("人员名称: 更新 %d 台设备（%s）", n, res.Note)
	}
}

// applyGuards 首次配置完成后一次性把防护落实到磁盘。
func applyGuards(st *store.Store, enableCFA bool) []string {
	var notes []string
	sysDir := st.SysPath()
	if err := guard.LockDownSystemDir(sysDir); err != nil {
		notes = append(notes, "系统目录加固失败: "+err.Error())
	} else {
		notes = append(notes, "系统目录已加固：版本库与回收站仅 SYSTEM 可写")
	}
	if enableCFA {
		exe, err := os.Executable()
		if err == nil {
			exe, _ = filepath.Abs(exe)
			if err := guard.EnableCFA(st.Root(), exe); err != nil {
				notes = append(notes, "受控文件夹访问启用失败: "+err.Error())
			} else {
				notes = append(notes, "已启用 Defender 受控文件夹访问")
			}
		}
	}
	return notes
}
