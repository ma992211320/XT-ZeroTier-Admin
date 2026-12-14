package srv

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/guard"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/ztsetup"
)

// handleStatus 储存端运行状态，「运行状态」页和用户端首页都读它。
func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	ok(w, s.Status())
}

// Status 汇总运行状态。储存端界面同进程直接调，不必绕 HTTP。
func (s *Server) Status() proto.ServerStatus {
	st := s.st.Settings()
	shares := s.st.ListShares()
	projects := 0
	for _, sh := range shares {
		projects += len(s.st.ListProjects(sh.ID))
	}
	total, pending := 0, 0
	for _, d := range s.st.ListDevices() {
		total++
		if d.Status == "pending" {
			pending++
		}
	}
	free, cap, _ := winsys.DiskUsage(s.st.Root())

	aclState := "未加固"
	if guard.SystemDirLocked(s.st.SysPath()) {
		aclState = "已加固（仅 SYSTEM 可写）"
	}
	scanState := "已关闭"
	if st.ScanUploads {
		scanState = "已开启"
	}
	lanState := "已关闭（只走 ZeroTier）"
	if st.LANDirectOn() {
		if addrs := s.lanAddrs(); len(addrs) > 0 {
			lanState = "已开启：" + strings.Join(addrs, "、")
		} else {
			lanState = "已开启（本机没有可用的局域网地址）"
		}
	}
	autoState := "已开启（凌晨 2～5 点）"
	if st.NoAutoUpdate {
		autoState = "已关闭"
	}

	return proto.ServerStatus{
		Version: s.version, ServerName: st.ServerName, Root: s.st.Root(),
		NetworkID: st.NetworkID, ListenIP: s.ListenIP(), ListenAddrs: s.ListenAddrs(), APIPort: st.APIPort,
		Configured: st.Configured, Shares: len(shares), Projects: projects,
		DevicesTotal: total, DevicesPend: pending,
		DiskFreeBytes: free, DiskTotalBytes: cap,
		GuardACL: aclState, GuardCFA: guard.CFAStatus(s.st.Root()), GuardScan: scanState,
		Uptime:    time.Since(s.startedAt).Truncate(time.Second).String(),
		LANDirect: lanState, AutoUpdate: autoState,
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	st := s.st.Settings()
	st.PanelTokenSet = strings.TrimSpace(st.PanelToken) != ""
	st.PanelToken = "" // 令牌不回显
	ok(w, st)
}

func (s *Server) handleSetSettings(w http.ResponseWriter, r *http.Request, d *store.Device) {
	old := s.st.Settings()
	var req struct {
		NetworkID     *string `json:"networkId"`
		ServerName    *string `json:"serverName"`
		KeepVersions  *int    `json:"keepVersions"`
		RecycleDays   *int    `json:"recycleDays"`
		ScanUploads   *bool   `json:"scanUploads"`
		Configured    *bool   `json:"configured"`
		PanelBase     *string `json:"panelBase"`
		PanelToken    *string `json:"panelToken"`
		DriveDisabled *bool   `json:"driveDisabled"`
		NoAutoUpdate  *bool   `json:"noAutoUpdate"`
		LANDirectOff  *bool   `json:"lanDirectOff"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	err := s.st.UpdateSettings(func(st *store.Settings) {
		if req.NetworkID != nil {
			st.NetworkID = *req.NetworkID
		}
		if req.ServerName != nil {
			st.ServerName = *req.ServerName
		}
		if req.KeepVersions != nil && *req.KeepVersions >= store.KeepVersionsMin &&
			*req.KeepVersions <= store.KeepVersionsMax {
			st.KeepVersions = *req.KeepVersions
		}
		if req.RecycleDays != nil && *req.RecycleDays >= 0 {
			st.RecycleDays = *req.RecycleDays
		}
		if req.ScanUploads != nil {
			st.ScanUploads = *req.ScanUploads
		}
		if req.NoAutoUpdate != nil {
			st.NoAutoUpdate = *req.NoAutoUpdate
		}
		if req.LANDirectOff != nil {
			st.LANDirectOff = *req.LANDirectOff
		}
		if req.Configured != nil {
			st.Configured = *req.Configured
		}
		if req.PanelBase != nil {
			st.PanelBase = strings.TrimSpace(*req.PanelBase)
		}
		// 令牌留空表示不改，避免界面回显空值把它清掉
		if req.PanelToken != nil && strings.TrimSpace(*req.PanelToken) != "" {
			st.PanelToken = strings.TrimSpace(*req.PanelToken)
		}
		if req.DriveDisabled != nil {
			st.DriveDisabled = *req.DriveDisabled
		}
	})
	if err != nil {
		failErr(w, err)
		return
	}
	if req.LANDirectOff != nil {
		s.notifyNetworkChanged()
	}
	if req.DriveDisabled != nil {
		target := "on"
		if *req.DriveDisabled {
			target = "off"
		}
		who := ""
		devID := ""
		if d != nil {
			who = d.Label()
			devID = d.ID
		}
		s.st.Audit(store.AuditEntry{Device: devID, Who: who, IP: clientIP(r),
			Action: "drive-toggle", Target: target})
	}
	s.ReloadGuard()
	out := s.st.Settings()
	if panelNamesSource(old) != panelNamesSource(out) {
		go s.SyncPanelNames(5 * time.Second)
	}
	out.PanelTokenSet = strings.TrimSpace(out.PanelToken) != ""
	out.PanelToken = ""
	ok(w, out)
}

// ---------------------------------------------------------------------------
// 共享管理
// ---------------------------------------------------------------------------

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		Name         string   `json:"name"`
		Categories   []string `json:"categories"`
		Types        []string `json:"types"`
		KeepVer      int      `json:"keepVer"`
		Kind         string   `json:"kind"`
		ExternalPath string   `json:"externalPath"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	var (
		sh  *store.Share
		err error
	)
	if req.Kind == store.ShareKindScan {
		sh, err = s.st.CreateScanShare(req.Name, req.ExternalPath)
	} else {
		sh, err = s.st.CreateShare(req.Name, req.Categories, req.KeepVer)
		if err == nil {
			types := req.Types
			if types == nil {
				types = store.DefaultTypes()
			}
			sh, err = s.st.SetShareTypes(sh.ID, types)
		}
	}
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "create-share", Target: sh.Name})
	s.notifyAclChanged()
	ok(w, sh)
}

func (s *Server) handleRebindScanShare(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID           string `json:"id"`
		ExternalPath string `json:"externalPath"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if s.scanChangeCheck != nil {
		if err := s.scanChangeCheck(req.ID); err != nil {
			fail(w, 409, err.Error())
			return
		}
	}
	sh, err := s.st.RebindScanShare(req.ID, req.ExternalPath)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "scan-rebind", Target: sh.Name})
	ok(w, sh)
}

func (s *Server) handleUpdateShare(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		ID         string   `json:"id"`
		Categories []string `json:"categories"`
		KeepVer    int      `json:"keepVer"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	sh, err := s.st.UpdateShare(req.ID, req.Categories, req.KeepVer)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, sh)
}

func (s *Server) handleSetShareTypes(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID    string   `json:"id"`
		Types []string `json:"types"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	sh, err := s.st.SetShareTypes(req.ID, req.Types)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "share-types", Target: sh.Name})
	ok(w, sh)
}

func (s *Server) handleRenameShareType(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID      string `json:"id"`
		OldName string `json:"oldName"`
		NewName string `json:"newName"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	sh, err := s.st.RenameShareType(req.ID, req.OldName, req.NewName)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "rename-share-type", Target: sh.Name + " " + req.OldName + " → " + req.NewName})
	ok(w, sh)
}

func (s *Server) handleAdminSetProjectTypes(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		IDs  []string `json:"ids"`
		Type string   `json:"type"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	out := s.st.SetProjectTypes(req.IDs, req.Type, "管理员")
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "set-project-types", Target: req.Type})
	ok(w, out)
}

func (s *Server) handleShareNoCreate(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID       string `json:"id"`
		NoCreate bool   `json:"noCreate"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	sh, err := s.st.SetShareNoCreate(req.ID, req.NoCreate)
	if err != nil {
		failErr(w, err)
		return
	}
	act := "share-allow-create"
	if req.NoCreate {
		act = "share-no-create"
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: act, Target: sh.Name})
	ok(w, sh)
}

func (s *Server) handleRenameShare(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	old, err := s.st.ShareByID(req.ID)
	if err != nil {
		failErr(w, err)
		return
	}
	oldName := old.Name
	sh, err := s.st.RenameShare(req.ID, req.Name)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "rename-share", Target: oldName + " → " + sh.Name})
	s.notifyAclChanged()
	ok(w, sh)
}

func (s *Server) handleReorderShares(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.ReorderShares(req.IDs); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "reorder-shares", Target: strings.Join(req.IDs, ",")})
	s.notifyAclChanged()
	ok(w, s.st.ListShares())
}

func (s *Server) handleRenameProject(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	old, err := s.st.ProjectByID(req.ID)
	if err != nil {
		failErr(w, err)
		return
	}
	oldName := old.Name
	p, err := s.st.RenameProject(req.ID, req.Name)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "rename-project", Target: oldName + " → " + p.Name})
	ok(w, p)
}

func (s *Server) handleDeleteShare(w http.ResponseWriter, r *http.Request, d *store.Device) {
	id := r.URL.Query().Get("id")
	if s.scanChangeCheck != nil {
		if err := s.scanChangeCheck(id); err != nil {
			fail(w, 409, err.Error())
			return
		}
	}
	if err := s.st.DeleteShare(id); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: "管理员", IP: clientIP(r),
		Action: "delete-share", Target: id})
	s.notifyAclChanged()
	ok(w, nil)
}

// ---------------------------------------------------------------------------
// 设备与权限
// ---------------------------------------------------------------------------

func (s *Server) handleListDevices(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	devs := s.st.ListDevices()
	deviceNames := s.cachedPanelDeviceNames()
	out := make([]proto.Device, 0, len(devs))
	for _, d := range devs {
		perms := map[string]proto.Perm{}
		for k, v := range d.Perms {
			perms[k] = proto.Perm{Download: v.Download, Upload: v.Upload, Delete: v.Delete, Move: v.Move, Cloud: v.Cloud}
		}
		r := s.roleOf(d)
		var remark *proto.DeviceRemark
		if d.Remark != (store.DeviceRemark{}) {
			value := proto.DeviceRemark(d.Remark)
			remark = &value
		}
		out = append(out, proto.Device{
			ID: d.ID, Machine: d.Machine, User: d.User, IP: d.IP,
			DisplayName: d.ShownName(), ZeroTierName: deviceNames.Lookup(d.ZeroTierNodeID, d.IP), Status: d.Status,
			Admin: d.Admin || r == proto.RoleOwner || r == proto.RoleDeputy, Role: r,
			Perms: perms, Note: d.Note, Remark: remark,
			CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt,
			AccountID: d.VerifiedAccountID(), AccountName: d.AccountName,
			AccountVerified: d.VerifiedAccountID() > 0,
		})
	}
	ok(w, out)
}

func (s *Server) handleDeviceStatus(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.SetDeviceStatus(req.ID, req.Status, req.Note); err != nil {
		failErr(w, err)
		return
	}
	// 解冻时同时清掉熔断统计，否则一上线又被历史事件顶回冻结
	if req.Status == "approved" {
		s.brk.Reset(req.ID)
	}
	s.st.Audit(store.AuditEntry{Who: "管理员", IP: clientIP(r),
		Action: "device-" + req.Status, Target: req.ID, Result: req.Note})
	s.notifyAclChanged()
	if req.Status == "approved" {
		ok(w, s.trySyncDisplayNames())
		return
	}
	ok(w, nil)
}

func (s *Server) handleDevicePerms(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		ID    string                `json:"id"`
		Admin *bool                 `json:"admin"`
		Perms map[string]store.Perm `json:"perms"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.SetPermsBy(req.ID, req.Perms, actorName(adminDevice)); err != nil {
		failErr(w, err)
		return
	}
	if req.Admin != nil {
		if err := s.st.SetDeviceAdmin(req.ID, *req.Admin); err != nil {
			failErr(w, err)
			return
		}
	}
	s.st.Audit(store.AuditEntry{Who: "管理员", IP: clientIP(r),
		Action: "device-perms", Target: req.ID})
	s.notifyAclChanged()
	ok(w, nil)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	id := r.URL.Query().Get("id")
	if err := s.st.DeleteDevice(id); err != nil {
		failErr(w, err)
		return
	}
	s.brk.Reset(id)
	s.notifyAclChanged()
	ok(w, nil)
}

// ---------------------------------------------------------------------------
// 审计
// ---------------------------------------------------------------------------

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	month := q.Get("month")
	src := s.st.ReadAudit(month, limit)
	out := make([]proto.AuditEntry, 0, len(src))
	for _, e := range src {
		out = append(out, proto.AuditEntry{
			Time: e.Time, Device: e.Device, Who: e.Who, IP: e.IP,
			Action: e.Action, Target: e.Target, Bytes: e.Bytes, Result: e.Result,
		})
	}
	file := ""
	if m, err := store.NormalizeAuditMonth(month); err == nil {
		file = "audit-" + m + ".log"
	}
	ok(w, proto.AuditPage{
		Months:     s.st.AuditMonths(),
		Entries:    out,
		Dir:        s.st.SysPath(store.AuditDir),
		File:       file,
		Lines:      s.st.CountAuditLines(month),
		State:      s.st.AuditFileState(month),
		WriteError: s.st.LastAuditError(),
	})
}

// handleAuditExport 读指定月份的原始审计文件，供设置界面另存。
func (s *Server) handleAuditExport(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	month, content, err := s.st.ReadAuditFile(r.URL.Query().Get("month"))
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, map[string]any{
		"month":   month,
		"content": string(content),
	})
}

// ---------------------------------------------------------------------------
// 防护开关
// ---------------------------------------------------------------------------

// handleLockdown 对 _系统 目录做 ACL 加固。
func (s *Server) handleLockdown(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	if err := guard.LockDownSystemDir(s.st.SysPath()); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Who: "管理员", IP: clientIP(r), Action: "guard-lockdown",
		Target: s.st.SysPath()})
	ok(w, map[string]string{"state": "已加固（仅 SYSTEM 可写）"})
}

// handleCFA 开关 Defender 受控文件夹访问。
func (s *Server) handleCFA(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		failErr(w, err)
		return
	}
	exe, _ = filepath.Abs(exe)

	if req.Enable {
		err = guard.EnableCFA(s.st.Root(), exe)
	} else {
		err = guard.DisableCFA(s.st.Root(), exe)
	}
	if err != nil {
		failErr(w, err)
		return
	}
	_ = s.st.UpdateSettings(func(st *store.Settings) { st.EnableCFA = req.Enable })
	ok(w, map[string]string{"state": guard.CFAStatus(s.st.Root())})
}

func ztStatusMap() map[string]any {
	nets := winsys.ZeroTierNetworks()
	if nets == nil {
		nets = []string{}
	}
	var addrs []string
	for _, ad := range winsys.ZeroTierAddrs() {
		addrs = append(addrs, ad.IP.String())
	}
	if addrs == nil {
		addrs = []string{}
	}
	return map[string]any{
		"installed": winsys.ZeroTierInstalled(),
		"address":   winsys.ZeroTierAddress(),
		"networks":  nets,
		"addrs":     addrs,
		"category":  winsys.ZeroTierNetworkCategory(),
	}
}

func ztTmpDir() string {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = `C:\ProgramData`
	}
	return filepath.Join(dir, "PinmingProjects", "tmp")
}

// handleZeroTierStatus 本机 ZeroTier 安装、地址、已加入网络。
func (s *Server) handleZeroTierStatus(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	ok(w, ztStatusMap())
}

// handleZeroTierInstall 未装则从面板下 MSI 并静默安装（服务已是 SYSTEM）。
func (s *Server) handleZeroTierInstall(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		PanelBase string `json:"panelBase"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if !s.ztInstallMu.TryLock() {
		fail(w, http.StatusConflict, "正在安装 ZeroTier，请稍候")
		return
	}
	defer s.ztInstallMu.Unlock()

	if winsys.ZeroTierInstalled() {
		ok(w, ztStatusMap())
		return
	}
	base := strings.TrimSpace(req.PanelBase)
	configured := s.st.Settings().PanelBase
	if !ztsetup.AllowedPanelBase(base, configured) {
		fail(w, http.StatusBadRequest, "面板地址不在允许列表（须为 https 且是官方或已保存的地址）")
		return
	}
	info, err := update.CheckZeroTier(base, 15*time.Second)
	if err != nil {
		fail(w, http.StatusBadGateway, "获取安装包信息失败: "+err.Error())
		return
	}
	if info == nil {
		fail(w, http.StatusBadRequest, "面板暂未发布 ZeroTier 安装包，请联系管理员")
		return
	}
	msi, err := update.Download(info, ztTmpDir(), 10*time.Minute, nil)
	if err != nil {
		fail(w, http.StatusBadGateway, "下载安装包失败: "+err.Error())
		return
	}
	if err := ztsetup.InstallMSI(msi); err != nil {
		s.st.Audit(store.AuditEntry{Who: "储存端", Action: "zerotier-install", Target: info.Version, Result: err.Error()})
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.st.Audit(store.AuditEntry{Who: "储存端", Action: "zerotier-install", Target: info.Version, Result: "ok"})
	st := ztStatusMap()
	st["rebootSuggested"] = false
	ok(w, st)
}

// handleZeroTierJoin 加入 ZeroTier 网络并记下网络 ID。
func (s *Server) handleZeroTierJoin(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		NetworkID string `json:"networkId"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	nwid := strings.ToLower(strings.TrimSpace(req.NetworkID))
	if !ztsetup.IsNWID(nwid) {
		fail(w, http.StatusBadRequest, "ZeroTier 网络 ID 应为 16 位十六进制")
		return
	}
	if !winsys.ZeroTierInstalled() {
		fail(w, http.StatusBadRequest, "本机没装 ZeroTier，请先安装 ZeroTier One 再回来配置")
		return
	}
	already := false
	for _, id := range winsys.ZeroTierNetworks() {
		if id == nwid {
			already = true
			break
		}
	}
	out := "已在该网络中"
	if !already {
		out = winsys.ZeroTierJoin(nwid)
	}
	_ = s.st.UpdateSettings(func(st *store.Settings) { st.NetworkID = nwid })
	_ = winsys.SetZeroTierPrivate()
	s.st.Audit(store.AuditEntry{Who: "储存端", Action: "zerotier-join", Target: nwid, Result: "ok"})
	ok(w, map[string]any{
		"output":   out,
		"networks": winsys.ZeroTierNetworks(),
		"addrs":    winsys.ZeroTierAddrs(),
		"skipped":  already,
	})
}

// handleRefreshNames 从面板拉「IP → 人名」，刷进设备表，权限页显示人名而不是机器名。
func (s *Server) handleRefreshNames(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	out := s.trySyncDisplayNames()
	if msg, _ := out["error"].(string); msg != "" && out["fetched"] == 0 {
		if strings.HasPrefix(msg, "还没配齐") {
			fail(w, http.StatusBadRequest, msg)
			return
		}
		fail(w, http.StatusBadGateway, msg)
		return
	}
	ok(w, map[string]any{
		"note": out["note"], "warn": out["warn"],
		"updated": out["nameSynced"], "fetched": out["fetched"],
	})
}

// trySyncDisplayNames 从面板拉人名。配置不齐或失败不抛错，调用方决定是否挡下。
func (s *Server) trySyncDisplayNames() map[string]any {
	out := map[string]any{"nameSynced": 0, "fetched": 0, "note": "", "warn": ""}
	st := s.st.Settings()
	nwid := strings.ToLower(strings.TrimSpace(st.NetworkID))
	if nwid == "" {
		if nets := winsys.ZeroTierNetworks(); len(nets) > 0 {
			nwid = nets[0]
			_ = s.st.UpdateSettings(func(cur *store.Settings) { cur.NetworkID = nwid })
			st.NetworkID = nwid
		}
	}
	if msg := panelPullMissing(st); msg != "" {
		out["warn"] = msg
		out["error"] = msg
		return out
	}
	n, res := s.SyncPanelNames(15 * time.Second)
	if res.Warn != "" && len(res.Names) == 0 {
		msg := explainPanelPull(res.Warn, nwid)
		out["warn"] = msg
		out["error"] = msg
		return out
	}
	out["nameSynced"] = n
	out["fetched"] = len(res.Names)
	out["note"] = res.Note
	out["warn"] = res.Warn
	return out
}

// panelPullMissing 拉人名还缺哪几项。只填地址不填令牌会走到这里。
func panelPullMissing(st store.Settings) string {
	var miss []string
	if strings.TrimSpace(st.PanelBase) == "" {
		miss = append(miss, "面板地址")
	}
	if strings.TrimSpace(st.PanelToken) == "" {
		miss = append(miss, "面板令牌")
	}
	if strings.TrimSpace(st.NetworkID) == "" {
		miss = append(miss, "ZeroTier 网络 ID")
	}
	if len(miss) == 0 {
		return ""
	}
	return "还没配齐：" + strings.Join(miss, "、") +
		"。令牌请到面板后台「协助端令牌」发放，必须和本机 ZeroTier 网络是同一张网。只保存地址、不填令牌不能拉取。"
}

func explainPanelPull(warn, nwid string) string {
	low := strings.ToLower(warn)
	if strings.Contains(low, "拒绝") || strings.Contains(low, "403") {
		return "面板拒绝访问：令牌无效或已吊销，或令牌绑定的网络不是本机这张网（网络 ID：" + nwid + "）。请到面板「协助端令牌」重新发放。"
	}
	if strings.Contains(low, "timeout") || strings.Contains(low, "超时") || strings.Contains(low, "deadline") {
		return "储存端访问面板超时，请确认这台机器能打开面板地址。"
	}
	return warn
}

func (s *Server) handleSidecarCaps(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	list := s.st.ListSidecarCaps()
	out := make([]proto.SidecarCapItem, 0, len(list))
	for _, it := range list {
		out = append(out, proto.SidecarCapItem{
			ShareName:   it.ShareName,
			ProjectName: it.ProjectName,
			Category:    it.Category,
			RelDir:      it.RelDir,
			Name:        it.Name,
			Folder:      it.Folder,
			OpenRel:     it.OpenRel,
			Sidecars:    it.Sidecars,
			Limit:       it.Limit,
		})
	}
	ok(w, out)
}
