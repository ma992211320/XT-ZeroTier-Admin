package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/printsvc"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
)

// App 设置界面绑定到前端的方法（window.go.main.App）。
// 界面以管理员身份运行，装驱动、加打印机都在这里做；服务只看设置文件。
type App struct {
	ctx      context.Context
	spool    rprint.Spooler
	mu       sync.Mutex // 串行化改设置
	quitting bool       // 更新时主动退出，关闭前不再检查服务
}

// NewApp 新建界面后端。
func NewApp() *App { return &App{spool: rprint.Cached(rprint.NewSpooler(), 5*time.Second)} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// 首次打开（绿色版）或服务被停掉时，顺手装好并启动服务
	go func() {
		if serviceState() != "运行中" {
			if err := installService(); err != nil {
				wruntime.LogErrorf(ctx, "安装服务失败: %v", err)
			}
		}
	}()
}

// beforeClose 点右上角关闭时：打印靠后台服务，窗口关了不影响。
// 但服务没在跑时关掉窗口就打不了了：先试着把服务拉起来，拉不起来就只最小化并提示。
func (a *App) beforeClose(ctx context.Context) bool {
	if a.quitting || serviceState() == "运行中" {
		return false
	}
	_ = installService()
	for i := 0; i < 10; i++ {
		if serviceState() == "运行中" {
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
	wruntime.WindowMinimise(ctx)
	wruntime.EventsEmit(ctx, "svc-down")
	return true
}

func (a *App) show() {
	if a.ctx != nil {
		wruntime.WindowUnminimise(a.ctx)
		wruntime.WindowShow(a.ctx)
	}
}

// RemoteView 界面上的一台远程打印机。
type RemoteView struct {
	rprint.Remote
	Exists bool `json:"exists"` // 本机打印机还在（用户可能在控制面板里删了）
}

// AppState 界面一次拿全的状态。
type AppState struct {
	Paid     bool                 `json:"paid"`
	Role     string               `json:"role"` // 收费版：server 服务端 / client 用户端；免费版为空
	Version  string               `json:"version"`
	Machine  string               `json:"machine"`
	Service  string               `json:"service"`
	ZTAddrs  []string             `json:"ztAddrs"`
	LANAddrs []string             `json:"lanAddrs"`
	Share    rprint.ShareConfig   `json:"share"`
	Printers []rprint.PrinterInfo `json:"printers"`
	Remotes  []RemoteView         `json:"remotes"`
	Jobs     []rprint.JobRecord   `json:"jobs"`
	Error    string               `json:"error"`
}

func ipList(list []winsys.ZTAddr) []string {
	out := []string{}
	for _, a := range list {
		out = append(out, a.IP.String())
	}
	return out
}

// State 当前状态。
func (a *App) State() AppState {
	st := AppState{
		Paid:     rprint.PaidEdition,
		Role:     rprint.PaidRole,
		Version:  AppVersion,
		Machine:  winsys.Hostname(),
		Service:  serviceState(),
		ZTAddrs:  ipList(winsys.ZeroTierAddrs()),
		LANAddrs: ipList(winsys.LANAddrs()),
		Printers: []rprint.PrinterInfo{},
		Remotes:  []RemoteView{},
	}
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		st.Error = "读设置失败: " + err.Error()
		return st
	}
	st.Share = cfg.Share
	all, err := a.spool.Printers()
	if err != nil {
		st.Error = err.Error()
	}
	names := map[string]bool{}
	for _, p := range all {
		names[strings.ToLower(p.Name)] = true
		if !rprint.IsForwardPort(p.Port) {
			st.Printers = append(st.Printers, p)
		}
	}
	for _, r := range cfg.Remotes {
		st.Remotes = append(st.Remotes, RemoteView{Remote: r, Exists: names[strings.ToLower(r.LocalName)]})
	}
	st.Jobs = rprint.RecentJobs(rprint.JobLogPath(), 50)
	return st
}

// SaveShare 保存共享设置：开关、共享哪几台、口令。
func (a *App) SaveShare(enabled bool, printers []string, key string) string {
	if rprint.PaidEdition {
		return "请为每台打印机设置单价后保存收费共享"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if enabled && len(printers) == 0 {
		return "请至少勾选一台要共享的打印机"
	}
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return "读设置失败: " + err.Error()
	}
	cfg.Share.Enabled = enabled
	cfg.Share.Printers = printers
	cfg.Share.Key = strings.TrimSpace(key)
	if enabled {
		// 只放行本机所在网段（ZeroTier、局域网），公网来的连接进不来
		if err := winsys.EnsureFirewallRule(fwRule, cfg.Share.Port, "TCP", "LocalSubnet"); err != nil {
			return err.Error()
		}
		_ = winsys.SetZeroTierPrivate()
	} else {
		_ = winsys.RemoveFirewallRule(fwRule)
	}
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		return "保存失败: " + err.Error()
	}
	return a.ensureService()
}

func (a *App) ensureService() string {
	if serviceState() == "运行中" {
		return ""
	}
	if err := installService(); err != nil {
		return "设置已保存，但后台服务没能启动: " + err.Error()
	}
	return ""
}

// RepairService 重新安装并启动后台服务。
func (a *App) RepairService() string {
	if err := installService(); err != nil {
		return err.Error()
	}
	return ""
}

// ScanResult 搜索结果。
type ScanResult struct {
	Hosts []rprint.FoundHost `json:"hosts"`
	Error string             `json:"error"`
}

// Scan 在 ZeroTier 和局域网里找共享了打印机的电脑。manual 是手动填的地址（空格或逗号分隔）。
func (a *App) Scan(manual, key string) ScanResult {
	if rprint.PaidRole == "server" {
		return ScanResult{Error: serverNoRemote}
	}
	var extra []string
	for _, f := range strings.FieldsFunc(manual, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == ';' }) {
		f = strings.TrimSpace(f)
		if net.ParseIP(f) == nil {
			return ScanResult{Error: "「" + f + "」不是 IP 地址"}
		}
		extra = append(extra, f)
	}
	if len(extra) == 0 && len(winsys.ZeroTierAddrs()) == 0 && len(winsys.LANAddrs()) == 0 {
		return ScanResult{Error: "本机没有连上 ZeroTier 网络，也没有局域网地址"}
	}
	hosts := rprint.Scan(rprint.DefaultPort, strings.TrimSpace(key), extra)
	// 本机自己也开着共享时会搜到自己，去掉
	self := winsys.Hostname()
	out := make([]rprint.FoundHost, 0, len(hosts))
	for _, h := range hosts {
		if !strings.EqualFold(h.Info.Name, self) {
			out = append(out, h)
		}
	}
	return ScanResult{Hosts: out}
}

// AddRemote 添加一台远程打印机：装驱动、建端口和打印机、写设置。首次要拷驱动，可能要一两分钟。
func (a *App) AddRemote(addr, key, printer, localName string) string {
	if rprint.PaidRole == "server" {
		return serverNoRemote
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key = strings.TrimSpace(key)
	localName = strings.TrimSpace(localName)
	if localName == "" {
		return "请填打印机在本机显示的名字"
	}
	if strings.ContainsAny(localName, `\/,!`) {
		return `名字里不能有 \ / , ! 这些符号`
	}
	info, err := rprint.FetchInfo(addr, rprint.DefaultPort, key, 30*time.Second)
	if err != nil {
		return "连不上共享端: " + err.Error()
	}
	if !info.Authorized {
		return "访问口令不对"
	}
	var target *rprint.PrinterInfo
	for i := range info.Printers {
		if info.Printers[i].Name == printer {
			target = &info.Printers[i]
		}
	}
	if target == nil {
		return "共享端没有共享「" + printer + "」"
	}
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return "读设置失败: " + err.Error()
	}
	for _, r := range cfg.Remotes {
		if r.HostName == info.Name && r.Printer == printer {
			return "这台打印机已经添加过了：「" + r.LocalName + "」"
		}
	}
	if rprint.PrinterExists(localName) {
		return "本机已经有叫「" + localName + "」的打印机，换个名字"
	}
	port, err := cfg.FreeLocalPort()
	if err != nil {
		return err.Error()
	}
	if rprint.PaidEdition {
		if !info.Paid {
			return "请使用对方的收费版共享地址"
		}
		if err := a.paidAccess(target.Paid); err != nil {
			return err.Error()
		}
		if err := rprint.EnsurePaidDriverWithProgress(a.progress); err != nil {
			return err.Error()
		}
		target.Driver = rprint.PaidDriver
	} else {
		a.progress("正在安装驱动「" + target.Driver + "」…")
		if err := rprint.InstallDriver(addr, rprint.DefaultPort, key, printer, target.Driver); err != nil {
			return err.Error()
		}
	}
	a.progress("正在添加打印机…")
	if err := rprint.AddLocalPrinter(localName, target.Driver, port); err != nil {
		return err.Error()
	}
	cfg.Remotes = append(cfg.Remotes, rprint.Remote{
		ID:        rprint.NewID(),
		Paid:      target.Paid,
		HostName:  info.Name,
		Addrs:     hostAddrs(addr, info.Addrs),
		Port:      rprint.DefaultPort,
		Key:       key,
		Printer:   printer,
		Driver:    target.Driver,
		LocalName: localName,
		LocalPort: port,
		AddedAt:   time.Now().Format("2006-01-02 15:04"),
	})
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		_ = rprint.RemoveLocalPrinter(localName, port)
		return "保存失败: " + err.Error()
	}
	return a.ensureService()
}

// hostAddrs 共享端报来的地址在前（ZeroTier 优先），搜到它的地址兜底。
func hostAddrs(found string, reported []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, a := range append(append([]string{}, reported...), found) {
		if a != "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

func (a *App) progress(msg string) {
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, "progress", msg)
	}
}

// RemoveRemote 删除远程打印机。
func (a *App) RemoveRemote(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return "读设置失败: " + err.Error()
	}
	i, r := cfg.FindRemote(id)
	if r == nil {
		return ""
	}
	if err := rprint.RemoveLocalPrinter(r.LocalName, r.LocalPort); err != nil {
		return "删除打印机失败: " + err.Error()
	}
	cfg.Remotes = append(cfg.Remotes[:i], cfg.Remotes[i+1:]...)
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		return "保存失败: " + err.Error()
	}
	return ""
}

// RepairRemote 本机打印机被删了时重新建出来。
func (a *App) RepairRemote(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return "读设置失败: " + err.Error()
	}
	_, r := cfg.FindRemote(id)
	if r == nil {
		return "找不到这台打印机"
	}
	if rprint.PrinterExists(r.LocalName) {
		return ""
	}
	if rprint.PaidEdition {
		if err := a.paidAccess(r.Paid); err != nil {
			return err.Error()
		}
		if err := rprint.EnsurePaidDriverWithProgress(a.progress); err != nil {
			return err.Error()
		}
	}
	if !rprint.DriverInstalled(r.Driver) {
		var lastErr error = errors.New("没有地址")
		for _, addr := range r.Addrs {
			if lastErr = rprint.InstallDriver(addr, r.Port, r.Key, r.Printer, r.Driver); lastErr == nil {
				break
			}
		}
		if lastErr != nil {
			return lastErr.Error()
		}
	}
	if err := rprint.AddLocalPrinter(r.LocalName, r.Driver, r.LocalPort); err != nil {
		return err.Error()
	}
	return ""
}

// TestPage 打印 Windows 测试页。
func (a *App) TestPage(id string) string {
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return err.Error()
	}
	_, r := cfg.FindRemote(id)
	if r == nil {
		return "找不到这台打印机"
	}
	if err := rprint.PrintTestPage(r.LocalName); err != nil {
		return "打印测试页失败: " + err.Error()
	}
	return ""
}

// RemoteStatus 一台远程打印机的在线情况。
type RemoteStatus struct {
	Online  bool   `json:"online"`
	Status  string `json:"status"`
	Via     string `json:"via"`
	Latency int64  `json:"latency"` // 毫秒
}

// RemoteStatuses 逐台问共享端，返回 ID → 状态。同一台共享端只问一次。
func (a *App) RemoteStatuses() map[string]RemoteStatus {
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return map[string]RemoteStatus{}
	}
	type hostRes struct {
		info *rprint.HostInfo
		via  string
		ms   int64
	}
	byHost := map[string]*hostRes{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, r := range cfg.Remotes {
		k := r.HostName + "|" + r.Key
		if _, ok := byHost[k]; ok {
			continue
		}
		byHost[k] = &hostRes{}
		wg.Add(1)
		go func(k string, r rprint.Remote) {
			defer wg.Done()
			for _, addr := range r.Addrs {
				t := time.Now()
				info, err := rprint.FetchInfo(addr, r.Port, r.Key, 10*time.Second)
				if err == nil {
					mu.Lock()
					byHost[k] = &hostRes{info: info, via: addr, ms: time.Since(t).Milliseconds()}
					mu.Unlock()
					return
				}
			}
		}(k, r)
	}
	wg.Wait()
	out := map[string]RemoteStatus{}
	for _, r := range cfg.Remotes {
		h := byHost[r.HostName+"|"+r.Key]
		if h == nil || h.info == nil {
			out[r.ID] = RemoteStatus{Status: "连不上共享端（对方电脑关机、没开 XT远程打印 或 ZeroTier 没连上）"}
			continue
		}
		st := RemoteStatus{Status: "共享端已不再共享这台打印机", Via: h.via, Latency: h.ms}
		for _, p := range h.info.Printers {
			if p.Name == r.Printer {
				st.Online = p.Online
				st.Status = p.Status
				if p.Jobs > 0 {
					st.Status += fmt.Sprintf("，队列里 %d 份", p.Jobs)
				}
			}
		}
		out[r.ID] = st
	}
	return out
}

// ZTState 本机 ZeroTier 状态（含后台安装进度）。
func (a *App) ZTState(nwid string) printsvc.ZTView { return printsvc.ZTState(nwid) }

// ZTSetup 后台安装 ZeroTier 并加入网络，进度用 ZTState 轮询。
func (a *App) ZTSetup(nwid string) string {
	if err := printsvc.StartZTSetup(nwid); err != nil {
		return err.Error()
	}
	return ""
}

// OpenPrinters 打开系统的「打印机」窗口。
func (a *App) OpenPrinters() {
	_ = exec.Command("control", "printers").Start()
}

// OpenLogDir 打开日志目录。
func (a *App) OpenLogDir() {
	_ = winsys.OpenInExplorer(rprint.DataDir())
}

// ---------------------------------------------------------------------------
// 更新
// ---------------------------------------------------------------------------

// UpdateCheck CheckUpdate 的返回体。Available=false 且 Error 为空表示已是最新。
type UpdateCheck struct {
	Available bool    `json:"available"`
	Current   string  `json:"current"`
	Version   string  `json:"version"`
	SizeMB    float64 `json:"sizeMb"`
	Error     string  `json:"error"`
}

// CheckUpdate 查询有没有新版本。
func (a *App) CheckUpdate() UpdateCheck {
	r := UpdateCheck{Current: AppVersion}
	if rprint.PaidEdition {
		return r
	}
	info, err := update.Check("", update.ChannelPrinter, update.DetectEdition(), AppVersion, 8*time.Second)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if info != nil {
		r.Available, r.Version, r.SizeMB = true, info.Version, float64(info.Size)/1024/1024
	}
	return r
}

// DoUpdate 下载并安装新版。成功时界面自行退出。
func (a *App) DoUpdate() string {
	if rprint.PaidEdition {
		return "请从官网下载收费版安装包更新"
	}
	ch := update.DetectEdition()
	info, err := update.Resolve("", update.ChannelPrinter, ch, AppVersion, 8*time.Second, 30*time.Minute)
	if err != nil {
		return "检查更新失败: " + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}
	progress := func(done, total int64) {
		wruntime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}
	if ch == update.EditionSetup {
		path, err := update.Download(info, os.TempDir(), 10*time.Minute, progress)
		if err != nil {
			return "下载失败: " + err.Error()
		}
		if err := exec.Command(path, "/SILENT", "/NORESTART").Start(); err != nil {
			return "启动安装程序失败: " + err.Error()
		}
		a.quitting = true
		wruntime.Quit(a.ctx)
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return "定位当前程序失败: " + err.Error()
	}
	path, err := update.Download(info, filepath.Dir(exe), 10*time.Minute, progress)
	if err != nil {
		return "下载失败: " + err.Error()
	}
	wasRunning := serviceState() == "运行中"
	if err := stopServiceWait(); err != nil {
		os.Remove(path)
		return "停止服务失败: " + err.Error()
	}
	if _, err := update.ApplyPortable(path); err != nil {
		if wasRunning {
			_ = startService()
		}
		return err.Error()
	}
	if wasRunning {
		if err := startService(); err != nil {
			_ = update.RollbackPortable(exe)
			_ = startService()
			return "新版本已就位，但服务没能启动，已回滚: " + err.Error()
		}
	}
	if err := update.RestartSelf(exe); err != nil {
		return "新版本已就位，请手动重新打开"
	}
	update.ForceExitAfter(15 * time.Second)
	a.quitting = true
	wruntime.Quit(a.ctx)
	return ""
}
