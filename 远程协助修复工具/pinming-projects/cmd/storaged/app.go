package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/license"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/wintray"
)

// App 是储存端设置界面的后端。方法全部绑定给前端 JS 调用。
type App struct {
	scanCloudMu  sync.Mutex
	detailScopes detailScopeCache
	ctx          context.Context
	bs           *Bootstrap
	cli          *adminClient
	win          *wintray.Session
}

// NewApp 建界面后端。
func NewApp(bs *Bootstrap) *App {
	return &App{bs: bs, cli: newAdminClient(bs)}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.win != nil {
		a.win.Startup()
	}
	a.fitWindow()
}

// 默认窗口大小；屏幕放不下时取屏幕的 92%，再居中。
const (
	defaultWinW = 1360
	defaultWinH = 900
)

func (a *App) fitWindow() {
	screens, err := runtime.ScreenGetAll(a.ctx)
	if err != nil || len(screens) == 0 {
		return
	}
	sc := screens[0]
	for _, s := range screens {
		if s.IsCurrent || s.IsPrimary && !sc.IsCurrent {
			sc = s
		}
	}
	w, h := fitSize(sc.Size.Width, sc.Size.Height)
	runtime.WindowSetSize(a.ctx, w, h)
	runtime.WindowCenter(a.ctx)
}

func fitSize(screenW, screenH int) (int, int) {
	w, h := defaultWinW, defaultWinH
	if screenW > 0 && w > screenW*92/100 {
		w = screenW * 92 / 100
	}
	if screenH > 0 && h > screenH*92/100 {
		h = screenH * 92 / 100
	}
	return w, h
}

// ---------------------------------------------------------------------------
// 概览
// ---------------------------------------------------------------------------

// Overview 首屏需要的全部信息，一次拿完，界面少发几趟请求。
type Overview struct {
	Version       string             `json:"version"`
	Root          string             `json:"root"`
	ServiceState  string             `json:"serviceState"`
	ServiceAlive  bool               `json:"serviceAlive"`
	IsAdmin       bool               `json:"isAdmin"`
	ZeroTierOK    bool               `json:"zeroTierOK"`
	ZeroTierNets  []string           `json:"zeroTierNets"`
	ZeroTierAddrs []string           `json:"zeroTierAddrs"`
	NetCategory   string             `json:"netCategory"`
	Status        proto.ServerStatus `json:"status"`
	Problem       string             `json:"problem"`
}

// GetOverview 汇总本机环境与服务状态。
func (a *App) GetOverview() Overview {
	o := Overview{
		Version:      AppVersion,
		Root:         a.bs.Root,
		ServiceState: serviceState(),
		IsAdmin:      winsys.IsAdmin(),
		ZeroTierOK:   winsys.ZeroTierInstalled(),
		NetCategory:  winsys.ZeroTierNetworkCategory(),
	}
	if o.ZeroTierOK {
		o.ZeroTierNets = winsys.ZeroTierNetworks()
		for _, ad := range winsys.ZeroTierAddrs() {
			o.ZeroTierAddrs = append(o.ZeroTierAddrs, ad.IP.String())
		}
	}
	if a.cli.alive() {
		o.ServiceAlive = true
		_ = a.cli.get("/api/admin/status", &o.Status)
	}

	memberProb := connectMemberProblem(o)

	// 把「现在最该解决的一件事」直接说出来，别让用户自己拼线索
	switch {
	case !o.IsAdmin:
		o.Problem = "当前不是以管理员身份运行，权限相关的设置会失败。请右键「以管理员身份运行」。"
	case !license.StatusView(a.bs.Root).OK:
		msg := license.StatusView(a.bs.Root).Message
		if msg == "" {
			msg = "请先登录本站并激活储存端授权。"
		}
		o.Problem = msg
	case a.bs.Root == "":
		o.Problem = "还没设置项目库目录。请到「本机」选一个数据盘上的目录。"
	case o.ServiceState == "未安装":
		o.Problem = "储存端服务还没安装。请到「本机」安装并启动服务。"
	case !o.ServiceAlive:
		o.Problem = "服务已安装但连不上。点「启动服务」，仍不行就看日志 ProgramData\\PinmingProjects\\storaged.log。"
	case !o.ZeroTierOK:
		o.Problem = "本机没装 ZeroTier One。登录后可在「网络」一键安装，或先加入已有网络。"
	case a.expiredSavedNetwork(o.Status.NetworkID):
		o.Problem = "已保存的 ZeroTier 网络已过期。请到「网络」续费或更换网络。"
	case len(o.ZeroTierAddrs) == 0:
		o.Problem = "ZeroTier 还没分到 IP。请确认已加入网络并在管理面板里通过审核。"
	case memberProb != "":
		o.Problem = memberProb
	case o.NetCategory != "" && !netIsPrivate(o.NetCategory):
		o.Problem = "ZeroTier 网卡的网络类别是「" + o.NetCategory + "」，Windows 会收紧入站规则。建议设为专用。"
	case o.Status.Shares == 0:
		o.Problem = "还没建共享文件夹。请到「共享」建一个（比如 A公司）。"
	case o.Status.DevicesPend > 0:
		o.Problem = fmt.Sprintf("有 %d 台设备在等待批准，去「权限」里放行。", o.Status.DevicesPend)
	}
	return o
}

// ---------------------------------------------------------------------------
// 第 1 步：项目库目录与服务
// ---------------------------------------------------------------------------

// PickRoot 弹目录选择框，选中后写进引导配置。
func (a *App) PickRoot() (string, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择项目库目录（建议放在数据盘，不要放系统盘或桌面）",
	})
	if err != nil || dir == "" {
		return a.bs.Root, err
	}
	return a.SetRoot(dir)
}

// SetRoot 设置项目库目录。目录会被立即初始化出来，方便用户确认位置对不对。
func (a *App) SetRoot(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("目录不能为空")
	}
	st, err := store.Open(dir)
	if err != nil {
		return "", err
	}
	a.bs.Root = st.Root()
	if err := saveBootstrap(a.bs); err != nil {
		return "", err
	}
	return a.bs.Root, nil
}

// InstallService 安装并启动服务。
func (a *App) InstallService() (string, error) {
	if a.bs.Root == "" {
		return "", fmt.Errorf("请先设置项目库目录")
	}
	if _, err := license.Check(a.bs.Root, time.Now()); err != nil {
		return "", fmt.Errorf("请先登录本站并激活储存端授权")
	}
	return a.runServiceAction(installService)
}

// UninstallService 卸载服务（数据保留）。
func (a *App) UninstallService() (string, error) {
	if err := uninstallService(); err != nil {
		return "", err
	}
	return serviceState(), nil
}

// StartService 启动服务。
func (a *App) StartService() (string, error) {
	if _, err := license.Check(a.bs.Root, time.Now()); err != nil {
		return "", fmt.Errorf("请先登录本站并激活储存端授权")
	}
	return a.runServiceAction(startService)
}

// StopService 停止服务。
func (a *App) StopService() (string, error) {
	if err := stopService(); err != nil {
		return "", err
	}
	return serviceState(), nil
}

// RestartService 改完根目录等设置后重启服务使其生效。
func (a *App) RestartService() (string, error) {
	if _, err := license.Check(a.bs.Root, time.Now()); err != nil {
		return "", fmt.Errorf("请先登录本站并激活储存端授权")
	}
	return a.runServiceAction(func() error {
		if err := stopServiceWait(); err != nil {
			return err
		}
		return startService()
	})
}

func (a *App) waitAlive(d time.Duration) error {
	// 探活用独立的短超时，避免原有 60 秒 HTTP 超时拖住每次轮询。
	cli := *a.cli
	client := *a.cli.http
	cli.http = &client
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		client.Timeout = min(800*time.Millisecond, time.Until(deadline))
		if cli.alive() {
			return nil
		}
		if remaining := time.Until(deadline); remaining > 0 {
			time.Sleep(min(200*time.Millisecond, remaining))
		}
	}
	return fmt.Errorf("服务管理接口在 %s 内未就绪", d)
}

// runServiceAction 只有管理接口实际就绪后才返回成功，失败时附上本次
// 启动新增的日志。不能把上一次启动的旧错误当成本次的失败原因。
func (a *App) runServiceAction(action func() error) (string, error) {
	path := filepath.Join(filepath.Dir(bootstrapPath()), "storaged.log")
	var offset int64
	if info, err := os.Stat(path); err == nil {
		offset = info.Size()
	}
	err := action()
	if err == nil {
		err = a.waitAlive(10 * time.Second)
	}
	if err == nil {
		return serviceState(), nil
	}
	if f, openErr := os.Open(path); openErr == nil {
		defer f.Close()
		if info, statErr := f.Stat(); statErr == nil {
			if info.Size() < offset {
				offset = 0
			}
			offset = max(offset, info.Size()-4096)
			if _, seekErr := f.Seek(offset, io.SeekStart); seekErr == nil {
				if b, readErr := io.ReadAll(io.LimitReader(f, 4096)); readErr == nil && strings.TrimSpace(string(b)) != "" {
					return "", fmt.Errorf("%w\n本次服务日志:\n%s", err, strings.TrimSpace(string(b)))
				}
			}
		}
	}
	return "", fmt.Errorf("%w。日志位置: %s", err, path)
}

// JoinZeroTier 加入 ZeroTier 网络。
func (a *App) JoinZeroTier(networkID string) (map[string]any, error) {
	networkID = strings.ToLower(strings.TrimSpace(networkID))
	var out map[string]any
	err := a.cli.post("/api/admin/zerotier/join",
		map[string]string{"networkId": networkID}, &out)
	if err == nil {
		a.reportSessionZeroTier()
	}
	return out, err
}

// SetNetworkPrivate 把 ZeroTier 网卡设为专用网络。
func (a *App) SetNetworkPrivate() (string, error) {
	if err := winsys.SetZeroTierPrivate(); err != nil {
		return "", err
	}
	return winsys.ZeroTierNetworkCategory(), nil
}

// ---------------------------------------------------------------------------
// 第 2 步：共享文件夹
// ---------------------------------------------------------------------------

// DefaultCategories 默认分类模板，界面上作为勾选项的初始集合。
func (a *App) DefaultCategories() []string { return store.DefaultCategories() }

// DefaultTypes 默认业务类型，新建项目共享时作为勾选项。
func (a *App) DefaultTypes() []string { return store.DefaultTypes() }

// ListShares 全部共享（管理员视角，看得到所有）。
func (a *App) ListShares() ([]proto.Share, error) {
	var out []proto.Share
	err := a.cli.get("/api/shares", &out)
	return out, err
}

// AdminProject 管理端项目列表行，带上所属共享名。
type AdminProject struct {
	proto.Project
	ShareName string `json:"shareName"`
	ShareDir  string `json:"shareDir"`
}

// ListAllProjects 所有共享下的项目，供管理端浏览。
func (a *App) ListAllProjects() ([]AdminProject, error) {
	shares, err := a.ListShares()
	if err != nil {
		return nil, err
	}
	var out []AdminProject
	for _, sh := range shares {
		var ps []proto.Project
		if err := a.cli.get("/api/projects?shareId="+q(sh.ID), &ps); err != nil {
			return nil, err
		}
		for _, p := range ps {
			out = append(out, AdminProject{Project: p, ShareName: sh.Name, ShareDir: sh.Dir})
		}
	}
	if out == nil {
		out = []AdminProject{}
	}
	return out, nil
}

// CreateShare 新建项目共享。types 为业务类型；传 nil 时用默认 8 个。
func (a *App) CreateShare(name string, categories []string, keepVer int, types []string) (*store.Share, error) {
	return a.createShare(name, categories, keepVer, types, "", "")
}

// CreateScanShare 绑定本机已有目录为扫描共享，不搬文件。
func (a *App) CreateScanShare(name, externalPath string) (*store.Share, error) {
	return a.createShare(name, nil, 0, nil, store.ShareKindScan, externalPath)
}

func (a *App) createShare(name string, categories []string, keepVer int, types []string, kind, externalPath string) (*store.Share, error) {
	var sh store.Share
	body := map[string]any{
		"name": name, "categories": categories, "keepVer": keepVer,
	}
	if kind == "" {
		if types == nil {
			types = store.DefaultTypes()
		}
		body["types"] = types
	}
	if kind != "" {
		body["kind"] = kind
		body["externalPath"] = externalPath
	}
	err := a.cli.post("/api/admin/shares", body, &sh)
	if err != nil {
		return nil, err
	}
	return &sh, nil
}

// PickScanPath 选扫描共享要绑定的本机目录。
func (a *App) PickScanPath() (string, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择扫描共享目录（本机已有文件夹，不会搬家或复制）",
	})
	return dir, err
}

// OpenScanShare 打开扫描共享绑定的本机目录。
func (a *App) OpenScanShare(id string) error {
	shares, err := a.ListShares()
	if err != nil {
		return err
	}
	for _, sh := range shares {
		if sh.ID == id {
			if sh.Kind != store.ShareKindScan || sh.ExternalPath == "" {
				return fmt.Errorf("这不是扫描共享")
			}
			return winsys.OpenInExplorer(sh.ExternalPath)
		}
	}
	return fmt.Errorf("共享不存在")
}

// RebindScanShare 更换扫描共享绑定路径。
func (a *App) RebindScanShare(id, externalPath string) error {
	return a.cli.post("/api/admin/shares/rebind", map[string]any{
		"id": id, "externalPath": externalPath,
	}, nil)
}

// UpdateShare 改共享的分类模板与版本保留数。
func (a *App) UpdateShare(id string, categories []string, keepVer int) error {
	return a.cli.post("/api/admin/shares/update", map[string]any{
		"id": id, "categories": categories, "keepVer": keepVer,
	}, nil)
}

// SetShareTypes 整体替换业务类型模板。正在使用的类型不能删。
func (a *App) SetShareTypes(id string, types []string) error {
	return a.cli.post("/api/admin/shares/types", map[string]any{
		"id": id, "types": types,
	}, nil)
}

// RenameShareType 改业务类型名字，目录和项目一起改。
func (a *App) RenameShareType(id, oldName, newName string) error {
	return a.cli.post("/api/admin/shares/type-rename", map[string]any{
		"id": id, "oldName": oldName, "newName": newName,
	}, nil)
}

// SetProjectTypes 批量把项目改到某个业务类型。返回 JSON：[{id,name,ok,error}]。
func (a *App) SetProjectTypes(ids []string, typ string) (string, error) {
	var out []store.ProjectTypeResult
	if err := a.cli.post("/api/admin/projects/type", map[string]any{
		"ids": ids, "type": typ,
	}, &out); err != nil {
		return "", err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SetShareNoCreate 设置该共享是否禁止新建项目。
func (a *App) SetShareNoCreate(id string, noCreate bool) error {
	return a.cli.post("/api/admin/shares/nocreate", map[string]any{
		"id": id, "noCreate": noCreate,
	}, nil)
}

// RenameShare 改共享名并搬目录。
func (a *App) RenameShare(id, name string) error {
	return a.cli.post("/api/admin/shares/rename", map[string]any{
		"id": id, "name": name,
	}, nil)
}

// ReorderShares 按管理员指定的顺序重排共享，用户端左侧跟这个顺序。
func (a *App) ReorderShares(ids []string) error {
	return a.cli.post("/api/admin/shares/reorder", map[string]any{
		"ids": ids,
	}, nil)
}

// RenameProject 改项目名并搬目录。
func (a *App) RenameProject(id, name string) error {
	return a.cli.post("/api/admin/projects/rename", map[string]any{
		"id": id, "name": name,
	}, nil)
}

// DeleteShare 删共享（里面必须没有项目）。
func (a *App) DeleteShare(id string) error {
	return a.cli.del("/api/admin/shares?id=" + q(id))
}

// ---------------------------------------------------------------------------
// 第 3 步：权限
// ---------------------------------------------------------------------------

// ListDevices 设备列表（含待批准）。
func (a *App) ListDevices() ([]proto.Device, error) {
	var out []proto.Device
	err := a.cli.get("/api/admin/devices", &out)
	return out, err
}

// ApproveDevice 批准设备并一次性写入权限。返回体含批准时自动拉人名的结果。
// admin 参数已不用：副管理员改由 SetDeputy 按账号设置。
func (a *App) ApproveDevice(id string, perms map[string]store.Perm, _ bool) (map[string]any, error) {
	out := map[string]any{}
	if err := a.cli.post("/api/admin/devices/status",
		map[string]string{"id": id, "status": "approved"}, &out); err != nil {
		return nil, err
	}
	if err := a.cli.post("/api/admin/devices/perms",
		map[string]any{"id": id, "perms": perms}, nil); err != nil {
		return out, err
	}
	return out, nil
}

// SetDevicePerms 改权限矩阵。admin 参数已不用。
func (a *App) SetDevicePerms(id string, perms map[string]store.Perm, _ bool) error {
	return a.cli.post("/api/admin/devices/perms",
		map[string]any{"id": id, "perms": perms}, nil)
}

// GetMembers 成员汇总（管理员、副管理员、待转换的旧勾选数）。以 JSON 字符串回传，避免 Wails 丢嵌套切片。
func (a *App) GetMembers() (string, error) {
	var raw json.RawMessage
	if err := a.cli.get("/api/members", &raw); err != nil {
		return "", err
	}
	return string(raw), nil
}

// SetDeputy 把某账号设为或取消副管理员。
func (a *App) SetDeputy(accountID int, on bool) error {
	st, err := a.GetSettings()
	if err != nil {
		return err
	}
	ids := []int{}
	for _, id := range st.DeputyAccountIDs {
		if id != accountID {
			ids = append(ids, id)
		}
	}
	if on {
		ids = append(ids, accountID)
	}
	return a.cli.call(http.MethodPut, "/api/members/deputies", proto.DeputiesReq{AccountIDs: ids}, nil)
}

// MemberPrefill 待批准设备按其账号现有权限预填。
func (a *App) MemberPrefill(deviceID string) (map[string]store.Perm, error) {
	out := map[string]store.Perm{}
	err := a.cli.get("/api/members/prefill?deviceId="+q(deviceID), &out)
	return out, err
}

// SetDeviceStatus 改设备状态：approved / revoked / suspended。
func (a *App) SetDeviceStatus(id, status, note string) error {
	return a.cli.post("/api/admin/devices/status",
		map[string]string{"id": id, "status": status, "note": note}, nil)
}

// DeleteDevice 删除设备记录。
func (a *App) DeleteDevice(id string) error {
	return a.cli.del("/api/admin/devices?id=" + q(id))
}

// RefreshNames 从面板拉「IP → 人名」。
func (a *App) RefreshNames() (map[string]any, error) {
	var out map[string]any
	err := a.cli.post("/api/admin/refresh-names", struct{}{}, &out)
	return out, err
}

// ---------------------------------------------------------------------------
// 设置、审计、防护
// ---------------------------------------------------------------------------

// GetSettings 读设置。
func (a *App) GetSettings() (store.Settings, error) {
	var st store.Settings
	err := a.cli.get("/api/admin/settings", &st)
	return st, err
}

// SaveSettings 存设置。空字段表示不改。
func (a *App) SaveSettings(patch map[string]any) error {
	return a.cli.post("/api/admin/settings", patch, nil)
}

// SavePanel 保存面板地址和令牌。令牌空串表示不改已有值。
func (a *App) SavePanel(base, token string) error {
	patch := map[string]any{"panelBase": strings.TrimSpace(base)}
	if t := strings.TrimSpace(token); t != "" {
		patch["panelToken"] = t
	}
	return a.cli.post("/api/admin/settings", patch, nil)
}

// AuditView 设置界面审计页。Wails 回传嵌套结构体切片经常变成空数组，
// 条目和月份因此做成字符串，由前端自己解析。
type AuditView struct {
	Months     string `json:"months"`
	Entries    string `json:"entries"`
	Dir        string `json:"dir"`
	File       string `json:"file"`
	Count      int    `json:"count"`
	Lines      int    `json:"lines"`
	State      string `json:"state"`
	WriteError string `json:"writeError"`
}

// GetAudit 读审计日志。返回扁平字段，避免界面拿不到条目。
func (a *App) GetAudit(month string, limit int) (AuditView, error) {
	var page proto.AuditPage
	err := a.cli.get(fmt.Sprintf("/api/admin/audit?month=%s&limit=%d", q(month), limit), &page)
	if page.Entries == nil {
		page.Entries = []proto.AuditEntry{}
	}
	if page.Months == nil {
		page.Months = []string{}
	}
	raw, mErr := json.Marshal(map[string]any{"rows": page.Entries})
	if mErr != nil {
		return AuditView{}, mErr
	}
	return AuditView{
		Months:     strings.Join(page.Months, ","),
		Entries:    string(raw),
		Dir:        page.Dir,
		File:       page.File,
		Count:      len(page.Entries),
		Lines:      page.Lines,
		State:      page.State,
		WriteError: page.WriteError,
	}, err
}

// OpenAuditDir 用资源管理器打开审计日志目录。
// 加固后登录用户通常进不去 _系统，失败时请改用导出。
func (a *App) OpenAuditDir() (string, error) {
	var page proto.AuditPage
	if err := a.cli.get("/api/admin/audit?month=&limit=1", &page); err != nil {
		return "", err
	}
	if strings.TrimSpace(page.Dir) == "" {
		return "", fmt.Errorf("还没有审计目录")
	}
	if err := winsys.OpenInExplorer(page.Dir); err != nil {
		return "", fmt.Errorf("打不开日志目录（加固后登录用户通常进不去 _系统）。请用「导出本月」查看")
	}
	return "已打开 " + page.Dir, nil
}

// ExportAudit 把指定月份的审计日志另存为用户选择的 UTF-8 文本文件。
func (a *App) ExportAudit(month string) (string, error) {
	var out struct {
		Month   string `json:"month"`
		Content string `json:"content"`
	}
	if err := a.cli.get("/api/admin/audit/export?month="+q(strings.TrimSpace(month)), &out); err != nil {
		return "", err
	}
	if out.Month == "" {
		out.Month = strings.TrimSpace(month)
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出审计日志",
		DefaultFilename: "audit-" + out.Month + ".log",
		Filters: []runtime.FileFilter{{
			DisplayName: "文本文件 (*.log;*.txt)",
			Pattern:     "*.log;*.txt",
		}},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "已取消", nil
	}
	if err := os.WriteFile(path, []byte(out.Content), 0o600); err != nil {
		return "", err
	}
	return "已导出 " + path, nil
}

// Lockdown 对 _系统 目录做 ACL 加固。
func (a *App) Lockdown() (string, error) {
	var out map[string]string
	if err := a.cli.post("/api/admin/guard/lockdown", struct{}{}, &out); err != nil {
		return "", err
	}
	return out["state"], nil
}

// SetCFA 开关 Defender 受控文件夹访问。
func (a *App) SetCFA(enable bool) (string, error) {
	var out map[string]string
	if err := a.cli.post("/api/admin/guard/cfa",
		map[string]bool{"enable": enable}, &out); err != nil {
		return "", err
	}
	return out["state"], nil
}

// ListRecycle 回收站条目（顶层切片，避免 Wails 丢掉嵌套列表）。
func (a *App) ListRecycle() ([]proto.RecycleItem, error) {
	var out []proto.RecycleItem
	err := a.cli.get("/api/recycle", &out)
	if out == nil {
		out = []proto.RecycleItem{}
	}
	return out, err
}

// RestoreRecycle 把回收站条目放回原位置。
func (a *App) RestoreRecycle(id string) error {
	return a.cli.post("/api/recycle/restore", map[string]string{"id": id}, nil)
}

// PurgeRecycle 从回收站彻底删除一条。
func (a *App) PurgeRecycle(id string) error {
	return a.cli.del("/api/recycle?id=" + q(id))
}

// OpenRecycleDir 在资源管理器里打开项目库回收站目录。
func (a *App) OpenRecycleDir() error {
	return a.OpenUnderRoot(filepath.Join(store.SysDir, store.RecycleDir))
}

// OpenRoot 在资源管理器里打开项目库目录。
func (a *App) OpenRoot() error {
	if a.bs.Root == "" {
		return fmt.Errorf("还没设置项目库目录")
	}
	if _, err := os.Stat(a.bs.Root); err != nil {
		return fmt.Errorf("目录不存在: %s", a.bs.Root)
	}
	return winsys.OpenInExplorer(a.bs.Root)
}

// OpenProject 按项目 ID 打开磁盘目录（共享目录/项目目录）。
func (a *App) OpenProject(projectID string) error {
	projects, err := a.ListAllProjects()
	if err != nil {
		return err
	}
	for _, p := range projects {
		if p.ID != projectID {
			continue
		}
		shareDir := p.ShareDir
		if shareDir == "" {
			shareDir = p.ShareName
		}
		projDir := p.Dir
		if projDir == "" {
			projDir = p.Name
		}
		return a.OpenUnderRoot(filepath.Join(shareDir, projDir))
	}
	return fmt.Errorf("项目不存在")
}

// OpenUnderRoot 打开项目库下的相对目录（共享或项目）。
func (a *App) OpenUnderRoot(rel string) error {
	path, err := libraryDirectory(a.bs.Root, rel)
	if err != nil {
		return err
	}
	return winsys.OpenInExplorer(path)
}

func libraryDirectory(root, rel string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("还没设置项目库目录")
	}
	rel = filepath.Clean(filepath.FromSlash(rel))
	if rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("路径不在项目库内")
	}
	path, err := filepath.Abs(filepath.Join(root, rel))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("目录不存在: %s", path)
		}
		return "", fmt.Errorf("无法访问目录 %s: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("目标不是目录: %s", path)
	}
	return path, nil
}

// AdminToken 显示管理员令牌（排障用，界面上默认隐藏）。
func (a *App) AdminToken() string { return a.bs.AdminToken }

// DrivePage 储存端网盘页。
type DrivePage struct {
	Licensed bool                  `json:"licensed"`
	Enabled  bool                  `json:"enabled"`
	Message  string                `json:"message"`
	Quota    int64                 `json:"quota"`
	Users    []proto.DriveUserStat `json:"users"`
}

func (a *App) driveEnabled() bool {
	var st store.Settings
	if err := a.cli.get("/api/admin/settings", &st); err != nil {
		return true
	}
	return st.DriveOn()
}

// DriveOverview 每用户占用与当前锁。
func (a *App) DriveOverview() DrivePage {
	enabled := a.driveEnabled()
	lic := license.StatusView(a.bs.Root)
	if !lic.OK {
		msg := lic.Message
		if msg == "" {
			msg = "请先激活本机储存端使用权"
		}
		return DrivePage{Licensed: false, Enabled: enabled, Message: msg, Users: []proto.DriveUserStat{}}
	}
	var out proto.DriveAdminOverview
	if err := a.cli.get("/api/admin/drive", &out); err != nil {
		return DrivePage{Licensed: true, Enabled: enabled, Message: err.Error(), Users: []proto.DriveUserStat{}}
	}
	if out.Users == nil {
		out.Users = []proto.DriveUserStat{}
	}
	return DrivePage{Licensed: true, Enabled: out.Enabled, Quota: out.Quota, Users: out.Users}
}

// SetDriveEnabled 打开或关闭全站个人网盘。关闭不要求使用权；再打开须已激活。不删除已有文件。
func (a *App) SetDriveEnabled(on bool) error {
	if on && !license.StatusView(a.bs.Root).OK {
		return fmt.Errorf("请先激活本机储存端使用权")
	}
	return a.cli.post("/api/admin/settings", map[string]any{"driveDisabled": !on}, nil)
}

// UnlockDriveFile 代为解锁。
func (a *App) UnlockDriveFile(accountID int, path string) error {
	if !license.StatusView(a.bs.Root).OK {
		return fmt.Errorf("请先激活本机储存端使用权")
	}
	return a.cli.post("/api/admin/drive/unlock", proto.DriveAdminUnlockReq{
		AccountID: accountID, Path: path,
	}, nil)
}

// SetDriveQuota 改默认或某账号网盘配额。accountID<=0 改默认；quotaGB<=0 且带账号则取消覆盖。
func (a *App) SetDriveQuota(quotaGB float64, accountID int) error {
	if !license.StatusView(a.bs.Root).OK {
		return fmt.Errorf("请先激活本机储存端使用权")
	}
	req := proto.DriveAdminQuotaReq{AccountID: accountID}
	if quotaGB > 0 {
		req.QuotaGB = &quotaGB
	} else if accountID <= 0 {
		return fmt.Errorf("请填写默认配额")
	}
	return a.cli.post("/api/admin/drive/quota", req, nil)
}

// PurgeDriveRecycle 清空某账号的网盘回收站，不可恢复。
func (a *App) PurgeDriveRecycle(accountID int) error {
	if !license.StatusView(a.bs.Root).OK {
		return fmt.Errorf("请先激活本机储存端使用权")
	}
	return a.cli.post("/api/admin/drive/purge-recycle", proto.DriveAdminPurgeRecycleReq{
		AccountID: accountID,
	}, nil)
}

// SidecarCaps 已达同名旁路上限的文件。
func (a *App) SidecarCaps() ([]proto.SidecarCapItem, error) {
	var out []proto.SidecarCapItem
	if err := a.cli.get("/api/admin/sidecar-caps", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []proto.SidecarCapItem{}
	}
	return out, nil
}
