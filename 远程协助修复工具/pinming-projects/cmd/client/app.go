package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/account"
	"pinming-projects/internal/drivesync"
	"pinming-projects/internal/placefs"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/windrag"
	"pinming-projects/internal/winplace"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/wintray"
)

// App 用户端界面的后端。方法全部绑定给前端调用。
type App struct {
	ctx        context.Context
	cli        *pmclient.Client
	q          *pmclient.Queue
	workCtx    context.Context
	tabs       *storageTabs
	tabManager *storageTabs
	tabID      string
	tabAccount int

	mu               sync.Mutex
	dropTgt          pmclient.UploadTarget // 当前浏览位置，拖拽文件时用它做落点
	dropOK           bool
	dropDesc         string
	healAt           time.Time // 上次按安装 ID 重新找储存端的时间
	regCache         proto.RegisterResp
	regAt            time.Time
	regKey           string
	connOK           bool
	storageProbe     storageProbeStability
	tabAccountProven bool

	placeOps   sync.Mutex
	placeMu    sync.Mutex
	placeSrv   *placefs.Server
	placeScope string
	placeWarn  string

	placeBootstrap <-chan struct{}

	win *wintray.Session

	drive    *drivesync.Engine
	scanSync *scanSyncState
	lockMu   sync.Mutex
	locked   map[string]bool
	hbOnce   sync.Once
	video    *videoHub

	driveSrvOn    bool
	driveSrvKnown bool

	installID string
	idc       identityCache

	cloud cloudState
}

// NewApp 建界面后端。
func NewApp(cfg *pmclient.Config) *App {
	return newStorageApp(pmclient.New(cfg), context.Background(), nil)
}

func newStorageApp(cli *pmclient.Client, workCtx context.Context, slots chan struct{}) *App {
	a := &App{cli: cli, workCtx: workCtx, locked: map[string]bool{}, driveSrvOn: true}
	a.scanSync = newScanSyncState(filepath.Join(filepath.Dir(pmclient.ConfigPath()), "scan-sync"))
	a.video = newVideoHub(
		func() string { return a.cli.BaseURL() },
		func() string {
			if a.cli.Config() == nil {
				return ""
			}
			return a.cli.Config().Secret
		},
		func() bool { return a.cli.Configured() },
		a.cli.Transport(),
	)
	a.q = pmclient.NewScopedQueue(workCtx, a.cli, a.onProgress, slots)
	a.q.SetOpener(winsys.OpenFile)
	a.q.SetCloud(cloudHook{a})
	a.drive = drivesync.New(a.cli, drivesync.Hooks{
		AccountID: a.accountID,
		Folder:    func() string { return a.cli.Config().DriveFolder },
		Enabled: func() bool {
			return a.cli.Configured() && a.cli.Config().DriveSync && a.accountID() > 0 && a.driveServerOn() &&
				a.driveBoundHere()
		},
		DeviceID: func() string { return a.cli.Config().DeviceID },
		OnNotify: func(msg string, err bool) {
			a.emit("toast", map[string]any{"msg": msg, "err": err})
		},
	})
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.win != nil {
		a.win.Startup()
	}
	a.fitWindow()
	clearPreviewCache()
	// 标签恢复入口前先处理上一进程留下的快捷方式，避免启动时覆盖。
	placesReady := make(chan struct{})
	a.placeBootstrap = placesReady
	hasAccount := a.accountID() > 0
	go func() {
		defer close(placesReady)
		if hasAccount {
			_ = winplace.ParkAll(exePath())
		} else {
			_ = winplace.RemoveOurs()
		}
	}()
	a.startStorageTabs(ctx)

	// 拖入由前端 OnFileDrop 确认落在文件区后再调 DropUpload。
}

func (a *App) workerContext() context.Context {
	if a.workCtx != nil {
		return a.workCtx
	}
	return context.Background()
}

// DropUpload 把拖入的本机路径加入当前浏览位置的上传队列。
// 前端在确认松手落点是文件区后调用。微信/QQ 虚拟附件没有本机路径。
func (a *App) DropUpload(paths []string) error {
	clean := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) == 0 {
		return fmt.Errorf("未识别到本机文件（微信/QQ 请先另存再拖），或改用上传按钮")
	}
	a.mu.Lock()
	tgt, okDrop, desc := a.dropTgt, a.dropOK, a.dropDesc
	a.mu.Unlock()
	if !okDrop {
		return fmt.Errorf("请先打开可以上传的文件夹，再把文件拖进来")
	}
	if tgt.ProjectID == "" && tgt.ShareID != "" {
		// 扫描共享交给前端先做同名处理，再走 UploadScanResolved
		a.emit("scan:drop", map[string]any{"paths": clean, "shareId": tgt.ShareID, "scanPath": tgt.ScanPath})
		return nil
	}
	ids, err := a.q.AddUploads(clean, tgt)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("已加入 %d 个文件到「%s」的上传队列", len(ids), desc)
	if len(ids) == 0 {
		msg = "已在「" + desc + "」创建文件夹"
	}
	a.emit("toast", map[string]any{"msg": msg})
	return nil
}

// DragOutFiles 把文件拖到桌面或资源管理器。
func (a *App) DragOutFiles(ids []string, names []string, sizes []int64) error {
	if len(ids) == 0 {
		return fmt.Errorf("没有可拖出的文件")
	}
	items := make([]windrag.Item, 0, len(ids))
	for i, id := range ids {
		name := "未命名"
		if i < len(names) && names[i] != "" {
			name = filepath.Base(names[i])
		}
		var sz int64
		if i < len(sizes) {
			sz = sizes[i]
		}
		items = append(items, windrag.Item{RelPath: name, Size: sz, FileID: id})
	}
	return a.startDrag(items)
}

// DragOutCategory 把一个分类拖成同名文件夹。
func (a *App) DragOutCategory(projectID, category string) error {
	if projectID == "" || category == "" {
		return fmt.Errorf("请先打开一个分类")
	}
	items := []windrag.Item{{RelPath: category, Dir: true}}
	if err := a.appendCatTree(&items, projectID, category, "", category); err != nil {
		return err
	}
	return a.startDrag(items)
}

// DragOutProject 把整个项目拖成「项目/分类/文件」目录树。
func (a *App) DragOutProject(projectID, projectName string, categories []string) error {
	if projectID == "" || projectName == "" {
		return fmt.Errorf("没有选中项目")
	}
	items := []windrag.Item{{RelPath: projectName, Dir: true}}
	if err := a.appendCatTree(&items, projectID, "", "", projectName); err != nil {
		return err
	}
	return a.startDrag(items)
}

func (a *App) appendCatTree(items *[]windrag.Item, projectID, category, rel, prefix string) error {
	files, err := a.cli.FilesIn(projectID, category, rel)
	if err != nil {
		return err
	}
	for _, f := range files {
		child, ok := windrag.JoinRel(prefix, f.Name)
		if !ok {
			continue
		}
		if f.IsDir {
			*items = append(*items, windrag.Item{RelPath: child, Dir: true})
			nextRel := f.Name
			if rel != "" {
				nextRel = rel + "/" + f.Name
			}
			if err := a.appendCatTree(items, projectID, category, nextRel, child); err != nil {
				return err
			}
			continue
		}
		*items = append(*items, windrag.Item{RelPath: child, Size: f.Size, FileID: f.ID})
	}
	return nil
}

func (a *App) startDrag(items []windrag.Item) error {
	prepared, skipped := windrag.Prepare(items)
	if len(skipped) > 0 {
		a.emit("toast", map[string]any{
			"msg": fmt.Sprintf("有 %d 个路径太长或名称不合法，已跳过", len(skipped)), "err": true})
	}
	if len(prepared) == 0 {
		return fmt.Errorf("没有可拖出的文件")
	}
	ctx, cancel := context.WithCancel(a.workerContext())
	defer cancel()
	return windrag.Drag(ctx, windrag.Request{
		Items: prepared,
		Open:  a.cli.OpenDownload,
		OnProgress: func(id, name string, done, total int64, state, msg string) {
			pct := 0.0
			if total > 0 {
				pct = float64(done) / float64(total) * 100
			}
			a.q.Report(pmclient.Progress{
				ID: id, Name: name, Kind: "download",
				Done: done, Total: total, Percent: pct, State: state, Message: msg,
			})
		},
		AttachCancel: a.q.BindCancel,
		DetachCancel: a.q.UnbindCancel,
	})
}

func (a *App) emit(name string, data any) {
	if a.tabManager != nil {
		if a.workerContext().Err() == nil {
			a.tabManager.app.emit("storage-event", storageEvent{ID: a.tabID, Name: name, Data: data})
		}
		return
	}
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, name, data)
	}
}

func (a *App) onProgress(p pmclient.Progress) {
	if a.tabManager != nil {
		a.tabManager.emitProgress(a.tabID, p)
	}
	a.emit("transfer", p)
}

// ---------------------------------------------------------------------------
// 连接
// ---------------------------------------------------------------------------

// ConnState 连接状态，界面首屏据此决定显示「连接向导」还是「文件浏览」。
type ConnState struct {
	Configured   bool   `json:"configured"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	ServerName   string `json:"serverName"`
	Status       string `json:"status"` // ok / pending / revoked / suspended / offline
	Message      string `json:"message"`
	Machine      string `json:"machine"`
	User         string `json:"user"`
	Version      string `json:"version"`
	DriveEnabled bool   `json:"driveEnabled"`
	// CatalogRev 储存端文件名目录版本。0 表示对方没有全局搜索。
	CatalogRev        int  `json:"catalogRev,omitempty"`
	CatalogQuery      bool `json:"catalogQuery,omitempty"`
	CatalogRefreshing bool `json:"catalogRefreshing,omitempty"`
	// Route 当前线路：lan 局域网直连 / zt ZeroTier；RouteHost 实际连的 IP。
	Route     string `json:"route,omitempty"`
	RouteHost string `json:"routeHost,omitempty"`
}

func (a *App) driveServerOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.driveSrvKnown {
		return true
	}
	return a.driveSrvOn
}

func (a *App) setDriveServerOn(on bool) {
	a.mu.Lock()
	known := a.driveSrvKnown
	prev := a.driveSrvOn
	a.driveSrvOn = on
	a.driveSrvKnown = true
	syncOn := a.cli != nil && a.cli.Config() != nil && a.cli.Config().DriveSync
	a.mu.Unlock()
	if prev && !on {
		a.UnlockDriveAll()
		if known || syncOn {
			a.emit("toast", map[string]any{"msg": "储存端已关闭个人网盘，同步已停止", "err": true})
		}
	}
}

func (a *App) errDriveOff() error {
	if a.driveServerOn() {
		return nil
	}
	return fmt.Errorf("储存端已关闭个人网盘")
}

const stateProbeTimeout = 4 * time.Second

func (a *App) markConnOK(ok bool) (was bool) {
	a.mu.Lock()
	was = a.connOK
	a.connOK = ok
	a.mu.Unlock()
	return was
}

func offlineOrRaw(host string, port int, err error) string {
	if pmclient.IsUnreachable(err) {
		return pmclient.OfflineMessage(host, port)
	}
	return err.Error()
}

// registerStatus 问储存端「我批没批」。已批准的结果缓存一分钟，换了储存端立刻重问。
func (a *App) registerStatus(d *authorizationDiagnostic) (proto.RegisterResp, error) {
	key := a.cli.ServerKey()
	a.mu.Lock()
	cached, at, ck := a.regCache, a.regAt, a.regKey
	a.mu.Unlock()
	if cached.Status == "approved" && ck == key && time.Since(at) < time.Minute {
		*d = authorizationDiagnostic{Source: "cache", Status: "approved"}
		return cached, nil
	}
	ctx, cancel := context.WithTimeout(a.workerContext(), stateProbeTimeout)
	ctx, probe := a.cli.TraceConnectionProbe(ctx)
	rr, err := a.cli.RegisterCtx(ctx)
	report := probe.Report()
	cancel()
	*d = authorizationDiagnostic{Source: "network", Probe: &report}
	if err == nil {
		d.Status = connectionStatusForLog(rr.Status)
	}
	a.mu.Lock()
	if err == nil {
		a.regCache, a.regAt, a.regKey = rr, time.Now(), key
	} else {
		a.regCache = proto.RegisterResp{}
	}
	a.mu.Unlock()
	return rr, err
}

// GetState 探一次储存端并返回当前连接状态。
func (a *App) GetState() ConnState {
	cfg := a.cli.Config()
	st := ConnState{
		Configured: a.cli.Configured(),
		Host:       cfg.Host,
		Port:       cfg.Port,
		Machine:    winsys.Hostname(),
		User:       winsys.CurrentUser(),
		Version:    AppVersion,
	}
	if !st.Configured {
		cleanConnectionLogs()
		st.Status = "offline"
		st.Message = "还没连接储存端。点「自动查找」，或者直接填储存端的 ZeroTier IP。"
		a.stabilizeStorageProbe(st)
		a.markConnOK(false)
		return st
	}

	diagnostic := connectionDiagnostic{
		StartedAt: time.Now(), ClientVersion: AppVersion,
		Authorization: authorizationDiagnostic{Source: "skipped"},
	}
	defer func() { diagnostic.finish(st.Status) }()
	hello, err := a.probeStorage(&diagnostic)
	if err != nil && len(cfg.LANAddrs) > 0 {
		// ZeroTier 没起来时，同一局域网里的储存端照样能连
		if mode, _ := a.cli.Route(); mode != "lan" {
			ctx, cancel := context.WithTimeout(a.workerContext(), stateProbeTimeout)
			a.cli.RefreshRoute(ctx, nil, true)
			cancel()
			if mode, _ := a.cli.Route(); mode == "lan" {
				hello, err = a.probeStorage(&diagnostic)
			}
		}
	}
	if err != nil {
		unreachable := pmclient.IsUnreachable(err)
		st.Status = "error"
		if unreachable {
			st.Status = "offline"
		}
		st.Message = offlineOrRaw(cfg.Host, cfg.Port, err)
		if previous, held := a.stabilizeStorageProbe(st); held {
			return previous
		}
		a.markConnOK(false)
		a.noteStorageReach(!unreachable)
		a.healAddress()
		return st
	}
	a.noteStorageReach(true)
	// 按安装 ID 认储存端；这个地址上换了一台就按切换处理
	if a.cli.NoteServer(hello) {
		a.afterServerSwitch()
	}
	a.adoptDriveServer()
	// 储存端报了局域网地址就去验一验、测测速，一分钟最多一次，不挡界面
	go a.cli.RefreshRoute(a.workerContext(), hello.LANAddrs, false)
	st.ServerName = hello.ServerName
	st.DriveEnabled = true
	if hello.DriveEnabled != nil {
		st.DriveEnabled = *hello.DriveEnabled
	}
	a.setDriveServerOn(st.DriveEnabled)
	if hello.APIVersion != proto.APIVersion {
		diagnostic.Note = "protocol_mismatch"
		st.Status = "error"
		st.Message = fmt.Sprintf("储存端协议版本 %d，用户端是 %d，请把两端升级到同一版本",
			hello.APIVersion, proto.APIVersion)
		a.stabilizeStorageProbe(st)
		a.markConnOK(false)
		return st
	}

	if f, err := account.Load(); err == nil && f != nil && f.User.ID > 0 && a.acceptsAccount(f.User.ID) {
		a.cli.SetPanelAccount(f.User.ID, strings.TrimSpace(f.User.Username))
	} else {
		a.cli.SetPanelAccount(0, "")
	}
	a.mu.Lock()
	a.installID = hello.InstallID
	a.mu.Unlock()
	a.cli.SetIdentity(a.identityFor(hello.InstallID))

	// 注册接口同时承担「查我批没批」的作用。已批准后一分钟查一次就够：
	// 中途被吊销，别的请求会先报错；没必要每 5 秒都去写一次储存端。
	rr, err := a.registerStatus(&diagnostic.Authorization)
	if err != nil {
		if pmclient.IsUnreachable(err) {
			st.Status = "offline"
		} else {
			// 储存端在线、只是回了错误（比如限频）：照实说，不报「下线」
			st.Status = "error"
		}
		st.Message = offlineOrRaw(cfg.Host, cfg.Port, err)
		if previous, held := a.stabilizeStorageProbe(st); held {
			return previous
		}
		a.markConnOK(false)
		return st
	}
	switch rr.Status {
	case "approved":
		if err := a.verifyTabAccount(); err != nil {
			st.Status, st.Message = "error", err.Error()
			a.stabilizeStorageProbe(st)
			a.markConnOK(false)
			return st
		}
		st.Status = "ok"
		st.Message = "已连接到「" + hello.ServerName + "」"
		st.Route, st.RouteHost = a.cli.Route()
		if st.Route == "lan" {
			st.Message += " · 局域网直连 " + st.RouteHost
		} else {
			st.Message += " · ZeroTier"
		}
		if !a.markConnOK(true) {
			a.wakeScanSync()
			a.pushAccountProfile()
			a.refreshMe()
		}
	case "pending":
		a.resetTabAccountProof()
		st.Status = "pending"
		st.Message = rr.Message
		a.markConnOK(false)
	default:
		a.resetTabAccountProof()
		st.Status = rr.Status
		st.Message = rr.Message
		a.markConnOK(false)
	}
	if st.Status == "ok" {
		st.CatalogRev, st.CatalogQuery = hello.CatalogRev, hello.CatalogQuery
		st.CatalogRefreshing = hello.CatalogRefreshing
	}
	a.stabilizeStorageProbe(st)
	return st
}

// Discover 广播查找同网络里的储存端。
func (a *App) Discover() ([]proto.DiscoverReply, error) {
	if err := a.requireZTReady(); err != nil {
		return nil, err
	}
	out, err := pmclient.Discover(2500 * time.Millisecond)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("没找到储存端。确认两台机器都在同一个 ZeroTier 网络里，" +
			"且储存端服务正在运行；也可以直接填 IP 连接")
	}
	return out, nil
}

// Connect 指定储存端地址并提交注册。
func (a *App) Connect(host string, port int) (ConnState, error) {
	if err := a.requireZTReady(); err != nil {
		return ConnState{}, err
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return ConnState{}, fmt.Errorf("请填写储存端 IP")
	}
	before := a.cli.ServerKey()
	a.cancelScanSync()
	if err := a.cli.SetServer(host, port); err != nil {
		return ConnState{}, err
	}
	st := a.GetState()
	if a.cli.ServerKey() != before {
		a.afterServerSwitch()
	}
	return st, nil
}

// MyZeroTierAddrs 本机的 ZeroTier 地址，排查「连不上」时给用户看。
func (a *App) MyZeroTierAddrs() []string {
	var out []string
	for _, ad := range winsys.ZeroTierAddrs() {
		out = append(out, ad.IP.String())
	}
	return out
}

// ---------------------------------------------------------------------------
// 浏览
// ---------------------------------------------------------------------------

// Shares 我有权限的共享。
func (a *App) Shares() ([]proto.Share, error) { return a.cli.Shares() }

// SearchCatalog 当前储存端上、这个人能看见的文件名目录。
func (a *App) SearchCatalog() (proto.CatalogResp, error) {
	return a.cli.SearchCatalog()
}

// SearchCatalogFor returns matching files and folders without sending the complete index.
func (a *App) SearchCatalogFor(query string, refresh bool) (proto.CatalogResp, error) {
	if a.scanCloudRoute() {
		return a.scanCloudSearch(a.workerContext(), query)
	}
	return a.cli.SearchCatalogFor(query, refresh)
}

// Projects 某共享下的项目。
func (a *App) Projects(shareID string) ([]proto.Project, error) {
	return a.cli.Projects(shareID)
}

// Files 列项目某一层；q 非空时搜索当前层及下级。
func (a *App) Files(projectID, category, relDir, q string) ([]proto.FileItem, error) {
	if strings.TrimSpace(q) == "" {
		return a.cli.FilesIn(projectID, category, relDir)
	}
	return a.cli.SearchFiles(projectID, category, relDir, q)
}

// MkdirCategory 在当前层建文件夹。分类与路径皆空时在项目根建分类文件夹。
func (a *App) MkdirCategory(projectID, category, relDir, name string) error {
	return a.cli.MkdirCategory(projectID, category, relDir, name)
}

// CreateProject 新建项目。typ 为业务类型，共享没有类型时留空。
func (a *App) CreateProject(shareID, name string, categories []string, typ string) (proto.Project, error) {
	return a.cli.CreateProject(shareID, name, categories, typ)
}

// RenameProject 改项目名（创建人或该共享有删除权限的人）。
func (a *App) RenameProject(id, name string) (proto.Project, error) {
	return a.cli.RenameProject(id, name)
}

// MoveProject 把项目搬到另一个项目共享。destType 为目标业务类型，可留空。
func (a *App) MoveProject(id, destShareID, destType string) (proto.Project, error) {
	return a.cli.MoveProject(id, destShareID, destType)
}

// SetProjectType 改项目的业务类型。typ 为空表示未分类。
func (a *App) SetProjectType(id, typ string) (proto.Project, error) {
	return a.cli.SetProjectType(id, typ)
}

// CloudArchiveProject 项目已存档：关掉云端快照（储存端先取回云端没收的文件）。
func (a *App) CloudArchiveProject(id string) error {
	return a.cli.CloudArchiveProject(id)
}

// VideoURL 返回本机播放地址。播放器拖动进度时，由此向储存端要对应片段。
func (a *App) VideoURL(fileID, drivePath, name string) (string, error) {
	if a.video == nil {
		return "", fmt.Errorf("播放不可用")
	}
	return a.video.url(fileID, drivePath, name)
}

// DeleteProject 删项目（进储存端回收站，30 天内可找回）。
func (a *App) DeleteProject(projectID string) error { return a.cli.DeleteProject(projectID) }

// DeleteFile 删文件（进储存端回收站）。
func (a *App) DeleteFile(fileID string) error { return a.cli.DeleteFile(fileID) }

// MoveFile 把项目文件挪到同一项目的另一个分类。
func (a *App) MoveFile(fileID, category string, overwrite bool) error {
	return a.cli.MoveFile(fileID, category, overwrite)
}

// RenameFile 改项目内文件或文件夹名。
func (a *App) RenameFile(fileID, name string) error {
	return a.cli.RenameFile(fileID, name)
}

// Versions 某文件的历史版本。
func (a *App) Versions(fileID string) ([]proto.VersionItem, error) {
	return a.cli.Versions(fileID)
}

// RestoreVersion 把历史版本还原为当前文件。
func (a *App) RestoreVersion(versionID string) error { return a.cli.RestoreVersion(versionID) }

// ListRecycle 当前账号能看到的回收站。
func (a *App) ListRecycle() ([]proto.RecycleItem, error) { return a.cli.ListRecycle() }

// RestoreRecycle 把回收站条目放回原位置。
func (a *App) RestoreRecycle(id string) error { return a.cli.RestoreRecycle(id) }

// PurgeRecycle 彻底删除自己回收站里的一条。
func (a *App) PurgeRecycle(id string) error { return a.cli.PurgeRecycle(id) }

// SetLocation 记录当前浏览位置，供拖拽上传确定落点。
func (a *App) SetLocation(shareID, projectID, category, desc string, canUpload bool, relDir string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropTgt = pmclient.UploadTarget{
		ShareID: shareID, ProjectID: projectID, Category: category, RelDir: relDir, Overwrite: true,
	}
	a.dropOK = canUpload && shareID != "" && projectID != ""
	a.dropDesc = desc
}

// SetScanLocation 记录扫描共享当前文件夹，供拖拽上传。
func (a *App) SetScanLocation(shareID, scanPath, desc string, canUpload bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropTgt = pmclient.UploadTarget{
		ShareID: shareID, ScanPath: scanPath, Overwrite: true,
	}
	a.dropOK = canUpload && shareID != ""
	a.dropDesc = desc
}

// ScanList 列出扫描共享某一层；q 非空时搜索当前路径及下级。
func (a *App) ScanList(shareID, rel, q string) ([]proto.ScanEntry, error) {
	if a.scanCloudRoute() {
		return a.scanCloudList(a.workerContext(), shareID, rel, strings.TrimSpace(q))
	}
	return a.cli.ScanBrowse(shareID, rel, strings.TrimSpace(q))
}

// ScanFolderCount 按需统计一个扫描文件夹及其下级的文件数。
func (a *App) ScanFolderCount(shareID, rel string) (int, error) {
	return a.cli.ScanFolderCount(shareID, rel)
}

// ScanMkdir 在扫描共享当前路径建文件夹。
func (a *App) ScanMkdir(shareID, rel, name string) error {
	return a.cli.ScanMkdir(shareID, rel, name)
}

// ScanRename 改扫描共享当前路径下的名字。
func (a *App) ScanRename(shareID, rel, oldName, newName string) error {
	return a.cli.ScanRename(shareID, rel, oldName, newName)
}

// ScanDelete 删除扫描共享中的文件或空文件夹。
func (a *App) ScanDelete(id string) error { return a.cli.ScanDelete(id) }

// ---------------------------------------------------------------------------
// 传输
// ---------------------------------------------------------------------------

// uploadFileFilters 上传对话框的后缀。第一项是 Windows 的默认筛选，
// 所以「所有文件」必须在最前，否则一打开只能看见工程后缀。
func uploadFileFilters() []wruntime.FileFilter {
	return []wruntime.FileFilter{
		{DisplayName: "所有文件", Pattern: "*.*"},
		{
			DisplayName: "工程文件（品茗 / 广联达等）",
			Pattern: strings.Join([]string{
				"*.pm", "*.pms", "*.pmd", "*.pmp", "*.yss", "*.zbs", "*.bds", "*.gcs",
				"*.gbq", "*.gbq5", "*.gbq6", "*.gqi", "*.gqy", "*.gsh", "*.gma",
				"*.gcl", "*.gjg", "*.ggj", "*.gpb", "*.gys", "*.gbx", "*.gbx4",
				"*.gxm", "*.xml",
			}, ";"),
		},
		{
			DisplayName: "办公与图纸",
			Pattern:     "*.pdf;*.doc;*.docx;*.xls;*.xlsx;*.ppt;*.pptx;*.dwg;*.dxf;*.rvt;*.jpg;*.jpeg;*.png",
		},
	}
}

// PickAndUpload 弹文件选择框并把选中的文件加入上传队列。
func (a *App) PickAndUpload(shareID, projectID, category string, overwrite bool, relDir string) (int, error) {
	title := "选择要上传的文件"
	if relDir != "" {
		title = "选择要上传到「" + relDir + "」的文件"
	} else if category != "" {
		title = "选择要上传到「" + category + "」的文件"
	}
	paths, err := wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   title,
		Filters: uploadFileFilters(),
	})
	if err != nil {
		return 0, err
	}
	if len(paths) == 0 {
		return 0, nil
	}
	return a.UploadPaths(paths, shareID, projectID, category, overwrite, relDir)
}

// PickAndUploadScan 上传文件到扫描共享当前文件夹。
func (a *App) PickAndUploadScan(shareID, scanPath string, overwrite bool) (int, error) {
	title := "选择要上传的文件"
	if scanPath != "" {
		title = "选择要上传到「" + scanPath + "」的文件"
	}
	paths, err := wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   title,
		Filters: uploadFileFilters(),
	})
	if err != nil {
		return 0, err
	}
	if len(paths) == 0 {
		return 0, nil
	}
	return a.UploadScanPaths(paths, shareID, scanPath, overwrite)
}

// PickFolderAndUpload 选一个文件夹，把里面的文件全部加入队列。
func (a *App) PickFolderAndUpload(shareID, projectID, category string, overwrite bool, relDir string) (int, error) {
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "选择要上传的文件夹（会保留目录结构）",
	})
	if err != nil || dir == "" {
		return 0, err
	}
	return a.UploadPaths([]string{dir}, shareID, projectID, category, overwrite, relDir)
}

// PickFolderAndUploadScan 把文件夹里的文件传到扫描共享当前路径。
func (a *App) PickFolderAndUploadScan(shareID, scanPath string, overwrite bool) (int, error) {
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "选择要上传的文件夹（会上传里面的所有文件）",
	})
	if err != nil || dir == "" {
		return 0, err
	}
	return a.UploadScanPaths([]string{dir}, shareID, scanPath, overwrite)
}

// UploadScanPaths 扫描共享上传入队。
func (a *App) UploadScanPaths(paths []string, shareID, scanPath string, overwrite bool) (int, error) {
	ids, err := a.q.AddUploads(paths, pmclient.UploadTarget{
		ShareID: shareID, ScanPath: scanPath, Overwrite: overwrite,
	})
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return -1, nil
	}
	return len(ids), nil
}

// PickScanFiles 选要传到扫描共享的文件，只返回路径；同名检查后再入队。
func (a *App) PickScanFiles(scanPath string) ([]string, error) {
	title := "选择要上传的文件"
	if scanPath != "" {
		title = "选择要上传到「" + scanPath + "」的文件"
	}
	return wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   title,
		Filters: uploadFileFilters(),
	})
}

// PickScanFolder 选要传到扫描共享的文件夹，只返回路径；没选返回空。
func (a *App) PickScanFolder() ([]string, error) {
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "选择要上传的文件夹（会上传里面的所有文件）",
	})
	if err != nil || dir == "" {
		return nil, err
	}
	return []string{dir}, nil
}

// PlanScanUpload 上传到扫描共享前找出同名文件，前端逐个问改名、替换还是跳过。
func (a *App) PlanScanUpload(paths []string, shareID, scanPath string) (*pmclient.ScanUploadPlan, error) {
	if a.cli == nil {
		return nil, fmt.Errorf("未连接储存端")
	}
	return a.cli.PlanScanUpload(shareID, scanPath, paths)
}

// UploadScanResolved 按同名处理结果入队，decisions 以本机路径为键。
// 没撞名的文件也不带覆盖：检查之后别人刚传了同名文件，储存端会另存为「名字 (2)」而不是盖掉。
// 返回任务数；只有空文件夹时 -1；全部跳过时 0。
func (a *App) UploadScanResolved(paths []string, shareID, scanPath string, decisions map[string]pmclient.ScanDecision) (int, error) {
	skipped := 0
	ids, err := a.q.AddUploadsWith(paths, pmclient.UploadTarget{
		ShareID: shareID, ScanPath: scanPath,
	}, func(f pmclient.UploadItem, t *pmclient.UploadTarget) bool {
		d, ok := decisions[f.Path]
		if !ok {
			return true
		}
		switch d.Action {
		case "skip":
			skipped++
			return false
		case "replace":
			t.Overwrite = true
		case "rename":
			t.Name = strings.TrimSpace(d.Name)
		}
		return true
	})
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		if skipped > 0 {
			return 0, nil
		}
		return -1, nil
	}
	return len(ids), nil
}

// UploadPaths 把给定路径加入上传队列，返回任务数。只有空文件夹时返回 -1。
func (a *App) UploadPaths(paths []string, shareID, projectID, category string, overwrite bool, relDir string) (int, error) {
	ids, err := a.q.AddUploads(paths, pmclient.UploadTarget{
		ShareID: shareID, ProjectID: projectID, Category: category, RelDir: relDir, Overwrite: overwrite,
	})
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return -1, nil
	}
	return len(ids), nil
}

// DownloadFiles 选目录后把若干文件加入下载队列。
func (a *App) DownloadFiles(fileIDs []string, names []string) (int, error) {
	if len(fileIDs) == 0 {
		return 0, fmt.Errorf("没有选中文件")
	}
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return 0, err
	}
	for i, id := range fileIDs {
		name := "下载文件"
		if i < len(names) {
			name = names[i]
		}
		if isScanCloudID(id) {
			f, err := decodeScanCloud(a.cloudClient(), id)
			if err != nil {
				return i, err
			}
			a.q.Add(pmclient.Task{Kind: "clouddl", Name: name, FileID: id, CloudFile: f.id, Size: f.size, CloudSHA: f.hash, LocalPath: dir})
		} else {
			a.q.Add(pmclient.Task{Kind: "download", Name: name, FileID: id, LocalPath: dir})
		}
	}
	return len(fileIDs), nil
}

// DownloadZip 打包下载项目。relPath 为当前子路径，"." 表示分类根；fileIDs 非空时只打包勾选。
func (a *App) DownloadZip(projectID, category, relPath, label string, fileIDs []string) error {
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return err
	}
	a.q.Add(pmclient.Task{Kind: "zip", Name: zipSaveName(label), ProjectID: projectID,
		Category: category, ZipPath: relPath, FileIDs: fileIDs, LocalPath: dir})
	return nil
}

// DownloadScanZip 打包下载扫描共享。fileIDs 非空时只打包勾选，否则打包 rel 目录。
func (a *App) DownloadScanZip(shareID, rel, label string, fileIDs []string) error {
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return err
	}
	a.q.Add(pmclient.Task{Kind: "zip", Name: zipSaveName(label), ShareID: shareID,
		Category: rel, FileIDs: fileIDs, LocalPath: dir})
	return nil
}

func zipSaveName(label string) string {
	label = strings.TrimSpace(label)
	label = strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_").Replace(label)
	if label == "" {
		label = "打包"
	}
	if !strings.HasSuffix(strings.ToLower(label), ".zip") {
		label += ".zip"
	}
	return label
}

// pickSaveDir 选保存目录，默认停在上次选过的位置。
func (a *App) pickSaveDir() (string, error) {
	cfg := a.cli.Config()
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:            "选择保存位置",
		DefaultDirectory: cfg.LastSave,
	})
	if err != nil || dir == "" {
		return "", err
	}
	_ = a.cli.UpdateConfig(func(c *pmclient.Config) { c.LastSave = dir })
	return dir, nil
}

// Transfers 当前传输队列。
func (a *App) Transfers() []pmclient.Progress { return a.q.List() }

// CancelTransfer 取消一项传输。
func (a *App) CancelTransfer(id string) {
	if a.tabs == nil {
		a.q.Cancel(id)
	} else if q := a.tabs.queueForTask(id); q != nil {
		q.Cancel(id)
	} else {
		a.tabs.cancelDetachedTask(id)
	}
}

// PauseTransfer 暂停一项上传或排队。
func (a *App) PauseTransfer(id string) {
	if a.tabs == nil {
		a.q.Pause(id)
	} else if q := a.tabs.queueForTask(id); q != nil {
		q.Pause(id)
	}
}

// ResumeTransfer 继续已暂停的上传。
func (a *App) ResumeTransfer(id string) {
	if a.tabs == nil {
		a.q.Resume(id)
	} else if q := a.tabs.queueForTask(id); q != nil {
		q.Resume(id)
	} else {
		a.emit("toast", map[string]any{"msg": "请先重新添加任务所属的储存端"})
	}
}

// ClearFinished 清掉已完成的条目。
func (a *App) ClearFinished() {
	if a.tabs != nil {
		a.tabs.clearFinished()
		return
	}
	a.q.ClearFinished()
}

// OpenFolder 在资源管理器里打开一个本地目录。
func (a *App) OpenFolder(dir string) error {
	if dir == "" {
		dir = a.cli.Config().LastSave
	}
	if dir == "" {
		return fmt.Errorf("还没有下载过文件")
	}
	return winsys.OpenInExplorer(filepath.Clean(dir))
}

// LastSaveDir 上次的下载目录。
func (a *App) LastSaveDir() string { return a.cli.Config().LastSave }

// OpenFile 用系统默认程序打开已下载的本地文件。
func (a *App) OpenFile(path string) error {
	path, err := existingFile(path)
	if err != nil {
		return err
	}
	return winsys.OpenFile(path)
}

// RevealFile 在资源管理器中选中已下载的本地文件。
func (a *App) RevealFile(path string) error {
	path, err := existingFile(path)
	if err != nil {
		return err
	}
	return winsys.RevealFile(path)
}

// PreviewFile 在线查看：缓存到临时目录后用系统默认程序打开。
// 已缓存且大小一致则直接打开（返回 true）；否则入队下载，完成后自动打开（返回 false）。
// 不写入 LastSave，也不进用户下载目录。
func (a *App) PreviewFile(fileID, name string, size int64) (bool, error) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return false, fmt.Errorf("没有指定文件")
	}
	cacheName := previewCacheName(fileID, name)
	dir := a.previewCacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, fmt.Errorf("无法创建预览目录: %w", err)
	}
	dest := filepath.Join(dir, cacheName)
	if fi, err := os.Stat(dest); err == nil && !fi.IsDir() && (size <= 0 || fi.Size() == size) {
		if err := winsys.OpenFile(dest); err != nil {
			return false, fmt.Errorf("无法用默认程序打开，请改用「下载」: %w", err)
		}
		return true, nil
	}
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("预览缓存无法更新: %w", err)
	}
	a.q.Add(pmclient.Task{
		Kind: "download", Name: cacheName, FileID: fileID,
		LocalPath: dir, OpenAfter: true,
	})
	return false, nil
}

// PreviewVersion 在线查看历史版本：缓存后用系统默认程序打开，不改项目当前文件。
func (a *App) PreviewVersion(versionID, name string, size int64) (bool, error) {
	versionID = strings.TrimSpace(versionID)
	if versionID == "" {
		return false, fmt.Errorf("没有指定版本")
	}
	cacheName := previewCacheName(versionID, name)
	dir := a.previewCacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, fmt.Errorf("无法创建预览目录: %w", err)
	}
	dest := filepath.Join(dir, cacheName)
	if fi, err := os.Stat(dest); err == nil && !fi.IsDir() && (size <= 0 || fi.Size() == size) {
		if err := winsys.OpenFile(dest); err != nil {
			return false, fmt.Errorf("无法用默认程序打开，请改用「下载」: %w", err)
		}
		return true, nil
	}
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("预览缓存无法更新: %w", err)
	}
	a.q.Add(pmclient.Task{
		Kind: "download", Name: cacheName, VersionID: versionID,
		LocalPath: dir, OpenAfter: true,
	})
	return false, nil
}

// DownloadVersion 把某个历史版本加入下载队列，保存到用户所选目录。
func (a *App) DownloadVersion(versionID, name, savedAt string) error {
	versionID = strings.TrimSpace(versionID)
	if versionID == "" {
		return fmt.Errorf("没有指定版本")
	}
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return err
	}
	a.q.Add(pmclient.Task{
		Kind: "download", Name: versionSaveName(name, savedAt),
		VersionID: versionID, LocalPath: dir,
	})
	return nil
}

func versionSaveName(orig, savedAt string) string {
	orig = filepath.Base(strings.TrimSpace(orig))
	ext := filepath.Ext(orig)
	stem := strings.TrimSuffix(orig, ext)
	stem = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, stem)
	if stem == "" || stem == "." || stem == ".." {
		stem = "历史版本"
	}
	stamp := strings.Map(func(r rune) rune {
		if r == ' ' || r == ':' {
			return '-'
		}
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(savedAt))
	if stamp == "" {
		return stem + ext
	}
	return stem + "_" + stamp + ext
}

const previewImageLimit = 8 << 20

// PreviewImageData 把图片读成 data URL，供预览窗格显示。非图片或过大返回空串。
func (a *App) PreviewImageData(fileID, name string, size int64) (string, error) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return "", fmt.Errorf("没有指定文件")
	}
	mime := imageMIME(name)
	if mime == "" {
		return "", nil
	}
	if size > previewImageLimit {
		return "", nil
	}
	rc, n, err := a.cli.OpenDownload(a.workerContext(), fileID)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	if n > previewImageLimit {
		return "", nil
	}
	b, err := io.ReadAll(io.LimitReader(rc, previewImageLimit+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > previewImageLimit {
		return "", nil
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

func imageMIME(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	default:
		return ""
	}
}

func existingFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("没有指定文件")
	}
	path = filepath.Clean(path)
	fi, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("文件不存在")
	}
	if fi.IsDir() {
		return "", fmt.Errorf("这是一个文件夹")
	}
	return path, nil
}

func previewCacheDir() string {
	return filepath.Join(os.TempDir(), "XT项目管理", "预览")
}

func (a *App) previewCacheDir() string {
	key := sha256.Sum256([]byte(a.cli.ServerKey()))
	return filepath.Join(previewCacheDir(), fmt.Sprintf("%x", key[:12]))
}

// clearPreviewCache 删掉在线查看的临时文件。阅读器占用时可能删不干净，忽略错误。
func clearPreviewCache() {
	_ = os.RemoveAll(previewCacheDir())
}

func previewCacheName(fileID, name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "预览文件"
	}
	short := fileID
	if len(short) > 12 {
		short = short[:12]
	}
	return short + "_" + name
}
