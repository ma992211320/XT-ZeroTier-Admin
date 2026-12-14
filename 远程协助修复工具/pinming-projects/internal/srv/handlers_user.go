package srv

import (
	"archive/zip"
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/guard"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

// handleHello 不需要令牌，用户端拿它确认「这个 IP 上确实是储存端」。
func (s *Server) handleHello(w http.ResponseWriter, _ *http.Request) {
	st := s.st.Settings()
	name := st.ServerName
	if name == "" {
		name = winsys.Hostname()
	}
	on := st.DriveOn()
	ok(w, proto.DiscoverReply{
		Magic:             proto.DiscoverMagic,
		ServerName:        name,
		Host:              s.ListenIP(),
		APIPort:           st.APIPort,
		Version:           s.version,
		APIVersion:        proto.APIVersion,
		NetworkID:         st.NetworkID,
		DriveEnabled:      &on,
		InstallID:         s.installID(),
		CatalogRev:        s.st.CatalogRev(),
		CatalogQuery:      true,
		CatalogRefreshing: s.st.CatalogRefreshing(),
		LANAddrs:          s.lanAddrs(),
	})
}

func (s *Server) handleSearchCatalog(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var rev int
	var items []store.CatalogItem
	query := r.URL.Query()
	if query.Has("q") {
		keyword := query.Get("q")
		if query.Get("refresh") == "1" && strings.TrimSpace(keyword) != "" {
			s.st.RequestCatalogRefresh()
		}
		var err error
		rev, items, err = s.st.QueryCatalog(r.Context(), d, keyword)
		if err != nil {
			failErr(w, err)
			return
		}
	} else {
		rev, items = s.st.CatalogFor(d)
	}
	out := make([]proto.CatalogItem, 0, len(items))
	for _, it := range items {
		out = append(out, proto.CatalogItem{
			Kind: it.Kind, ShareID: it.ShareID, ShareName: it.ShareName,
			ProjectID: it.ProjectID, ProjectName: it.ProjectName, Type: it.Type,
			Category: it.Category, Rel: it.Rel, Name: it.Name, IsDir: it.IsDir,
			ProjectRoot: it.ProjectRoot, FileID: it.FileID, AccountID: it.AccountID,
		})
	}
	ok(w, proto.CatalogResp{Rev: rev, Items: out, Refreshing: s.st.CatalogRefreshing()})
}

// handleRegister 设备注册。首次注册后处于待批准状态，管理员在储存端放行。
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		proto.RegisterReq
		Secret string `json:"secret"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if req.DeviceID == "" || req.Secret == "" {
		fail(w, http.StatusBadRequest, "注册信息不完整")
		return
	}
	// 只限「占新槽位、换密钥」的申请。已注册设备带对密钥来问批没批是用户端的常规轮询
	// （每 5 秒一次），不能算进去，否则一两分钟就被拦，界面还会误报储存端下线；
	// 同一出口 IP 后面有好几台电脑时更快。
	known := false
	if h := s.st.DeviceTokenHash(req.DeviceID); h != "" {
		known = subtle.ConstantTimeCompare([]byte(h), []byte(store.HashToken(req.Secret))) == 1
	}
	if !known && !s.regLimit.allow(clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "申请太频繁，请 10 分钟后再试")
		return
	}
	d, err := s.st.RegisterWithZeroTier(req.DeviceID, req.Machine, req.User, clientIP(r), req.Secret, req.ZeroTierNodeID)
	if err != nil {
		failErr(w, err)
		return
	}
	// 自报的 AccountID 不采信，只认网站身份票；姓名仅供待批准名单显示。
	if name := strings.TrimSpace(req.AccountName); name != "" {
		_ = s.st.SetDeviceProfile(d.ID, name, -1)
	}
	if req.Identity != nil {
		_ = s.applyIdentity(d, *req.Identity, clientIP(r))
	}
	if fresh, err := s.st.DeviceByID(d.ID); err == nil {
		d = fresh
	}
	s.notifyAclChanged()

	st := s.st.Settings()
	resp := proto.RegisterResp{
		Status:     d.Status,
		ServerName: st.ServerName,
		APIVersion: proto.APIVersion,
	}
	switch d.Status {
	case "approved":
		// 令牌明文本来就是客户端自己生成并持有的，这里只是确认它可用
		resp.Token = req.Secret
		resp.Message = "已接入"
	case "pending":
		resp.Message = "已提交申请，请联系管理员在储存端「权限管理」里批准这台机器"
	case "suspended":
		resp.Message = "本机已被冻结：" + d.Note
	default:
		resp.Message = "本机已被吊销，请联系管理员"
	}
	ok(w, resp)
}

func (s *Server) handleSetProfile(w http.ResponseWriter, r *http.Request, d *store.Device) {
	// 旧用户端还会带 accountId，一律忽略，账号只认 /api/identity。
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.SetDeviceProfile(d.ID, req.Name, -1); err != nil {
		failErr(w, err)
		return
	}
	ok(w, nil)
}

// handleShares 返回「我」有权限的共享。管理员看到全部。
func (s *Server) handleShares(w http.ResponseWriter, r *http.Request, d *store.Device) {
	showScan := d.Admin || wantsScan(r)
	var out []proto.Share
	for _, sh := range s.st.ListShares() {
		if sh.IsScan() && !showScan {
			continue
		}
		p := d.Can(sh.ID)
		if !p.Download && !p.Upload {
			continue
		}
		types := sh.Types
		if types == nil {
			types = []string{}
		}
		item := proto.Share{
			ID: sh.ID, Name: sh.Name, Dir: sh.Dir, Categories: sh.Categories, Types: types,
			KeepVer: sh.KeepVer, NoCreate: sh.NoCreate || sh.IsScan(), CreatedAt: sh.CreatedAt,
			Kind: store.ShareKindProject, CanDownload: p.Download, CanUpload: p.Upload,
			CanCreateProject: !sh.IsScan() && !sh.NoCreate && p.Upload,
			CanDelete:        p.Delete,
			CanMove:          !sh.IsScan() && p.Move,
			CanCloud:         !sh.IsScan() && p.Cloud,
		}
		if sh.IsScan() {
			item.Kind = store.ShareKindScan
			item.CanCreateProject = false
			if d.Admin {
				item.ExternalPath = sh.ExternalPath
			}
		}
		out = append(out, item)
	}
	if out == nil {
		out = []proto.Share{}
	}
	ok(w, out)
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request, d *store.Device) {
	shareID := r.URL.Query().Get("shareId")
	if !canRead(d, shareID) && !canWrite(d, shareID) {
		fail(w, http.StatusForbidden, "没有该共享的权限")
		return
	}
	var out []proto.Project
	for _, p := range s.st.ListProjects(shareID) {
		out = append(out, s.toProtoProject(p, d))
	}
	if out == nil {
		out = []proto.Project{}
	}
	ok(w, out)
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.CreateProjectReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if !canWrite(d, req.ShareID) {
		fail(w, http.StatusForbidden, "没有该共享的上传权限，无法建项目")
		return
	}
	sh, err := s.st.ShareByID(req.ShareID)
	if err != nil {
		failErr(w, err)
		return
	}
	if sh.IsScan() {
		fail(w, http.StatusForbidden, "扫描共享不能新建项目")
		return
	}
	if sh.NoCreate {
		fail(w, http.StatusForbidden, "该共享不允许新建项目")
		return
	}
	if len(sh.Types) > 0 && strings.TrimSpace(req.Type) == "" {
		fail(w, http.StatusBadRequest, "这个共享需要选择业务类型，请升级用户端")
		return
	}
	p, err := s.st.CreateProjectOwned(req.ShareID, req.Name, req.Categories, d.Label(), d.ID, req.Type)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "create-project", Target: req.Name})
	ok(w, s.toProtoProject(p, d))
}

// handleUserRenameProject 用户端改项目名：创建人或该共享有删除权限的人可以改。
func (s *Server) handleUserRenameProject(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.RenameProjectReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	p, sh, err := s.requireProject(d, req.ID, false)
	if err != nil {
		failErr(w, err)
		return
	}
	if sh.IsScan() {
		fail(w, http.StatusForbidden, "扫描共享没有项目，请用文件夹改名")
		return
	}
	if !canRenameProject(d, p) {
		fail(w, http.StatusForbidden, "只有建这个项目的人或有删除权限的人可以改名")
		return
	}
	oldName := p.Name
	got, err := s.st.RenameProject(req.ID, req.Name)
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "rename-project", Target: oldName + " → " + got.Name})
	ok(w, s.toProtoProject(got, d))
}

func (s *Server) handleMoveProject(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.MoveProjectReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	p, sh, err := s.requireProject(d, req.ID, false)
	if err != nil {
		failErr(w, err)
		return
	}
	if sh.IsScan() {
		fail(w, http.StatusForbidden, "扫描共享没有项目")
		return
	}
	if !d.Can(sh.ID).Move {
		fail(w, http.StatusForbidden, "没有该共享的移动权限，不能移动项目")
		return
	}
	dest, err := s.st.ShareByID(req.DestShareID)
	if err != nil {
		failErr(w, err)
		return
	}
	if dest.IsScan() {
		fail(w, http.StatusForbidden, "不能把项目移到扫描共享")
		return
	}
	if !canWrite(d, dest.ID) {
		fail(w, http.StatusForbidden, "没有目标共享的上传权限，不能移入")
		return
	}
	got, err := s.st.MoveProjectTo(req.ID, dest.ID, req.DestType, d.Label())
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "move-project", Target: sh.Name + "/" + p.Name + " → " + dest.Name + "/" + got.Name})
	ok(w, s.toProtoProject(got, d))
}

// handleCloudArchive 项目已存档：先把云端还没取回的文件收回本地，再关掉云端保留、删云端快照。
// 管理员、副管理员或该共享勾了「关闭云端」的人才能做。
func (s *Server) handleCloudArchive(w http.ResponseWriter, r *http.Request, d *store.Device) {
	p, sh, err := s.requireProject(d, r.PathValue("id"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	if !d.Can(sh.ID).Cloud && !s.isManager(d) {
		fail(w, http.StatusForbidden, "没有该共享的「关闭云端」权限，请找管理员在权限里勾选")
		return
	}
	s.mu.Lock()
	fn := s.cloudArchive
	s.mu.Unlock()
	if fn == nil {
		fail(w, http.StatusNotImplemented, "储存端还不支持云端")
		return
	}
	if err := fn(p.ID); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "cloud-archive", Target: p.Name})
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleSetProjectType(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.SetProjectTypeReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if req.ID == "" {
		req.ID = r.PathValue("id")
	}
	p, sh, err := s.requireProject(d, req.ID, false)
	if err != nil {
		failErr(w, err)
		return
	}
	if sh.IsScan() {
		fail(w, http.StatusForbidden, "扫描共享没有项目")
		return
	}
	if !d.Can(sh.ID).Move && !s.isManager(d) {
		fail(w, http.StatusForbidden, "没有该共享的移动权限，不能改业务类型")
		return
	}
	got, err := s.st.SetProjectType(req.ID, req.Type, d.Label())
	if err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "set-project-type", Target: p.Name + " → " + got.Type})
	ok(w, s.toProtoProject(got, d))
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request, d *store.Device) {
	id := r.URL.Query().Get("id")
	p, sh, err := s.requireProject(d, id, false)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canDelete(d, sh.ID) {
		fail(w, http.StatusForbidden, "没有该共享的删除权限，不能删除项目")
		return
	}
	if err := s.st.DeleteProject(id, d.Label(), d.ID); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "delete-project", Target: p.Name})
	ok(w, nil)
}

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q := r.URL.Query()
	p, _, err := s.requireProject(d, q.Get("projectId"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	files, err := s.st.SearchDir(p.ID, q.Get("category"), q.Get("path"), q.Get("q"))
	if err != nil {
		failErr(w, err)
		return
	}
	out := make([]proto.FileItem, 0, len(files))
	manager := s.isManager(d)
	for _, f := range files {
		vers := f.Versions
		if !manager {
			vers = 0
		}
		out = append(out, proto.FileItem{
			ID: f.ID, Name: f.Name, Size: f.Size,
			ModTime: f.ModTime, Versions: vers, IsDir: f.IsDir, RelPath: f.RelPath,
			FileCount: f.FileCount,
		})
	}
	ok(w, out)
}

func (s *Server) handleCategoryMkdir(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.CategoryMkdirReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	p, sh, err := s.requireProject(d, req.ProjectID, true)
	if err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.MkdirCategory(p.ID, req.Category, req.Path, req.Name); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "mkdir", Target: sh.Name + "/" + p.Name + "/" + joinScanAudit(req.Category, joinScanAudit(req.Path, req.Name))})
	ok(w, nil)
}

func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request, d *store.Device) {
	fileID := r.URL.Query().Get("f")
	ref, err := s.st.ResolveFile(fileID)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canDelete(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的删除权限，不能删除文件")
		return
	}
	if err := s.st.DeleteFile(fileID, d.Label(), d.ID); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "delete", Target: refTarget(ref)})
	s.noteFileActivity(ref, d, ref.Name, "删除")
	ok(w, nil)
}

func (s *Server) handleMoveFile(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.MoveFileReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	ref, err := s.st.ResolveFile(req.FileID)
	if err != nil {
		failErr(w, err)
		return
	}
	if ref.IsScan() {
		fail(w, http.StatusForbidden, "扫描共享请用改名或重新上传来调整位置")
		return
	}
	if !canWrite(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的上传权限，不能移动文件")
		return
	}
	if err := s.st.MoveFile(req.FileID, req.Category, req.Overwrite); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "move", Target: refTarget(ref) + " → " + req.Category})
	s.noteFileActivity(ref, d, ref.Name, "移动到「"+req.Category+"」")
	ok(w, nil)
}

func (s *Server) handleRenameFile(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.RenameFileReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	ref, err := s.st.ResolveFile(req.FileID)
	if err != nil {
		failErr(w, err)
		return
	}
	if ref.IsScan() {
		fail(w, http.StatusForbidden, "扫描共享请用扫描改名")
		return
	}
	if !canWrite(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的上传权限，不能改名")
		return
	}
	if err := s.st.RenameEntry(req.FileID, req.Name); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "rename", Target: refTarget(ref) + " → " + req.Name})
	s.noteFileActivity(ref, d, ref.Name, "重新命名原名："+entryLogName(ref)+"，新名："+req.Name)
	ok(w, nil)
}

// ---------------------------------------------------------------------------
// 上传
// ---------------------------------------------------------------------------

func (s *Server) handleUploadInit(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.UploadInitReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if v := s.ins.InspectName(req.Name); !v.OK {
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
			Action: "upload-blocked", Target: req.Name, Result: v.Reason})
		fail(w, http.StatusForbidden, v.Reason)
		return
	}

	if req.Kind == store.ShareKindScan {
		sh, err := requireScanShare(s, d, req.ShareID, true)
		if err != nil {
			failErr(w, err)
			return
		}
		id, chunks, received, skipped, err := s.st.InitScanUploadSum(d.ID, sh.ID, req.ScanPath, req.Name, req.Size, req.SHA256)
		if err != nil {
			failErr(w, err)
			return
		}
		ok(w, proto.UploadInitResp{
			UploadID: id, ChunkSize: store.ChunkSize, Chunks: chunks, Received: received, Skipped: skipped,
		})
		return
	}

	p, sh, err := s.requireProject(d, req.ProjectID, true)
	if err != nil {
		failErr(w, err)
		return
	}
	if sh.ID != req.ShareID {
		fail(w, http.StatusBadRequest, "共享与项目不匹配")
		return
	}

	id, chunks, received, skipped, err := s.st.InitUploadAtSum(d.ID, req.ShareID, p.ID, req.Category, req.RelDir, req.Name, req.Size, req.SHA256)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, proto.UploadInitResp{
		UploadID: id, ChunkSize: store.ChunkSize, Chunks: chunks, Received: received, Skipped: skipped,
	})
}

func (s *Server) handleUploadChunk(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q := r.URL.Query()
	if d.ID != adminDevice.ID {
		if err := s.st.CheckUploadOwner(q.Get("uploadId"), d.ID); err != nil {
			failErr(w, err)
			return
		}
	}
	if kind, err := s.st.UploadKind(q.Get("uploadId")); err == nil &&
		kind == store.KindDrive && !s.st.Settings().DriveOn() {
		failErr(w, store.ErrDriveDisabled)
		return
	}
	idx, err := strconv.Atoi(q.Get("index"))
	if err != nil {
		fail(w, http.StatusBadRequest, "块序号不合法")
		return
	}
	defer r.Body.Close()
	// 多给 1KB 余量，超出直接被 MaxBytesReader 掐断
	body := http.MaxBytesReader(w, r.Body, store.ChunkSize+1024)
	if err := s.st.WriteChunk(q.Get("uploadId"), idx, body); err != nil {
		failErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) handleUploadDone(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		UploadID  string `json:"uploadId"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}

	if d.ID != adminDevice.ID {
		if err := s.st.CheckUploadOwner(req.UploadID, d.ID); err != nil {
			failErr(w, err)
			return
		}
	}

	// 先合并到隔离区，此时文件还没进项目目录
	assembled, ref, err := s.st.AssembleUpload(req.UploadID)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canWrite(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的上传权限")
		return
	}

	// 准入检查：不过就留在隔离区，绝不进项目目录
	verdict := s.ins.InspectFile(assembled, ref.Name)
	if !verdict.OK {
		_ = s.st.RejectUpload(req.UploadID, verdict.Reason)
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
			Action: "upload-blocked", Target: refTarget(ref), Result: verdict.Reason})
		s.tripIfNeeded(d, guard.Event{Suspicious: true, Dir: ref.Category})
		fail(w, http.StatusForbidden, verdict.Reason)
		return
	}

	willOverwrite := false
	oldSize := int64(0)
	if fi, e := os.Stat(ref.Path); e == nil && !fi.IsDir() {
		willOverwrite = true
		oldSize = fi.Size()
	}
	name, archived, err := s.st.CommitUpload(req.UploadID, ref.Share.KeepVer, req.Overwrite)
	if err != nil {
		failErr(w, err)
		return
	}

	size := int64(0)
	if fi, err := os.Stat(ref.Path); err == nil {
		size = fi.Size()
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "upload", Target: refTarget(ref), Bytes: size})
	if !ref.IsScan() {
		if archived {
			s.noteFileActivity(ref, d, name, "修改重新上传老的文件"+store.SidecarName(ref.Name, 1)+"新文件"+name)
		} else if !willOverwrite || !req.Overwrite || oldSize == 0 {
			s.noteFileActivity(ref, d, name, "上传")
		}
	}

	// 扫描共享的覆盖同样计入熔断：勒索批量覆盖原始资料必须能冻住
	s.tripIfNeeded(d, guard.Event{Overwrote: archived || (ref.IsScan() && willOverwrite && req.Overwrite), Dir: ref.Category})

	fileID := ""
	if ref.IsScan() {
		fileID = store.EncodeScanID(ref.Share.ID, ref.ScanRel)
	} else {
		fileID = store.EncodeFileIDAt(ref.Share.ID, ref.Project.ID, ref.Category, ref.RelDir, name)
	}
	ok(w, proto.UploadDoneResp{
		OK: true, Name: name, Archived: archived, FileID: fileID,
	})
}

// tripIfNeeded 记一次上传行为，达到阈值就冻结设备并写审计。
func (s *Server) tripIfNeeded(d *store.Device, e guard.Event) {
	if d.Admin {
		return // 管理员（储存端本机界面）不参与熔断
	}
	trip, reason := s.brk.Record(d.ID, e)
	if !trip {
		return
	}
	_ = s.st.SetDeviceStatus(d.ID, "suspended", reason)
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(),
		Action: "circuit-break", Target: d.Machine, Result: reason})
	log.Printf("熔断: 设备 %s(%s) 已冻结 —— %s", d.Machine, d.ID, reason)
}

// ---------------------------------------------------------------------------
// 下载
// ---------------------------------------------------------------------------

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request, d *store.Device) {
	ref, fi, err := s.st.StatFile(r.URL.Query().Get("f"))
	if err != nil {
		failErr(w, err)
		return
	}
	if !canRead(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的下载权限")
		return
	}
	f, err := os.Open(ref.Path)
	if err != nil {
		fail(w, http.StatusNotFound, "文件已不存在")
		return
	}
	defer f.Close()

	setAttachment(w, ref.Name)
	// ServeContent 负责 Range / If-Range / 206，断点续传由它兜底
	http.ServeContent(w, r, ref.Name, fi.ModTime(), f)

	// Range 请求会被拆成多次，只在完整下载时记一条审计，免得刷屏
	if r.Header.Get("Range") == "" {
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
			Action: "download", Target: refTarget(ref), Bytes: fi.Size()})
		s.noteFileActivity(ref, d, ref.Name, "下载")
	}
}

// handleDownloadZip 把一个项目（或其中的文件夹、勾选文件）打包成 zip 流式下载。
// 先收齐清单并写下未压缩大小，再开始写包，避免客户端在第一个文件读出来之前拿不到进度。
func (s *Server) handleDownloadZip(w http.ResponseWriter, r *http.Request, d *store.Device) {
	q, err := requestValues(r)
	if err != nil {
		fail(w, http.StatusBadRequest, "打包参数无效")
		return
	}
	p, sh, err := s.requireProject(d, q.Get("projectId"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canRead(d, sh.ID) {
		fail(w, http.StatusForbidden, "没有该共享的下载权限")
		return
	}
	category := strings.TrimSpace(q.Get("category"))
	path := strings.TrimSpace(q.Get("path"))
	var items []zipItem
	err = s.st.WalkProjectScope(p.ID, category, path, q["f"], func(rel, full string, size int64) error {
		items = append(items, zipItem{Rel: rel, Full: full, Size: size})
		return nil
	})
	if err != nil {
		failErr(w, err)
		return
	}
	total, err := writeStoredZip(w, p.Name+".zip", items)
	if err != nil {
		log.Println("打包下载中断:", err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "download-zip", Target: sh.Name + "/" + p.Name, Bytes: total})
	s.st.AppendProjectActivity(p.ID, store.FormatActivity(zipScopeLabel(category, path, q["f"]), p.Name+".zip", activityWho(d), "打包下载"))
}

func zipScopeLabel(category, path string, ids []string) string {
	if len(cleanZipIDs(ids)) > 0 {
		return "所选文件"
	}
	path = strings.TrimSpace(path)
	if path != "" && path != "." {
		if category != "" {
			return category + "/" + path
		}
		return path
	}
	if category != "" {
		return category
	}
	return "整个项目"
}

func cleanZipIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			out = append(out, id)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// 版本与回收站
// ---------------------------------------------------------------------------

func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request, d *store.Device) {
	fileID := r.URL.Query().Get("f")
	ref, err := s.st.ResolveFile(fileID)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canRead(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的权限")
		return
	}
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, "只有管理员和副管理员可以查看历史版本")
		return
	}
	vers, err := s.st.ListVersions(fileID)
	if err != nil {
		failErr(w, err)
		return
	}
	out := make([]proto.VersionItem, 0, len(vers))
	for _, v := range vers {
		out = append(out, proto.VersionItem{ID: v.ID, Name: v.Name, Size: v.Size, SavedAt: v.SavedAt})
	}
	ok(w, out)
}

func (s *Server) handleDownloadVersion(w http.ResponseWriter, r *http.Request, d *store.Device) {
	ref, path, err := s.st.VersionPath(r.URL.Query().Get("v"))
	if err != nil {
		failErr(w, err)
		return
	}
	if !canRead(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的下载权限")
		return
	}
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, "只有管理员和副管理员可以查看历史版本")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, "历史版本已不存在")
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	setAttachment(w, "历史版本_"+ref.Name)
	http.ServeContent(w, r, ref.Name, fi.ModTime(), f)
}

func (s *Server) handleRestoreVersion(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		VersionID string `json:"versionId"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	ref, _, err := s.st.VersionPath(req.VersionID)
	if err != nil {
		failErr(w, err)
		return
	}
	if !canWrite(d, ref.Share.ID) {
		fail(w, http.StatusForbidden, "没有该共享的上传权限，不能还原版本")
		return
	}
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, "只有管理员和副管理员可以查看历史版本")
		return
	}
	if err := s.st.RestoreVersion(req.VersionID, ref.Share.KeepVer); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "restore-version", Target: refTarget(ref)})
	s.noteFileActivity(ref, d, ref.Name, "还原历史版本")
	ok(w, nil)
}

func (s *Server) handleListRecycle(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	items := s.st.ListRecycle()
	out := make([]proto.RecycleItem, 0, len(items))
	for _, it := range items {
		if !recycleVisibleTo(d, it) {
			continue
		}
		own := d.Admin || store.RecycleOwnedBy(d.ID, d.Label(), it)
		out = append(out, proto.RecycleItem{
			ID: it.ID, Name: it.Name, Where: it.Where,
			Size: it.Size, DeletedAt: it.DeletedAt, DeletedBy: it.DeletedBy,
			IsDir: it.IsDir, CanRestore: own, CanPurge: own,
		})
	}
	ok(w, out)
}

func (s *Server) handleRestoreRecycle(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	it, err := s.st.RecycleByID(req.ID)
	if err != nil {
		failErr(w, err)
		return
	}
	if !recycleOperableBy(d, it) {
		fail(w, http.StatusForbidden, "只能还原自己删除的文件")
		return
	}
	if err := s.st.RestoreRecycle(req.ID); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "restore-recycle", Target: it.Where + "/" + it.Name})
	ok(w, nil)
}

func (s *Server) handlePurgeRecycle(w http.ResponseWriter, r *http.Request, d *store.Device) {
	id := r.URL.Query().Get("id")
	it, err := s.st.RecycleByID(id)
	if err != nil {
		failErr(w, err)
		return
	}
	if !recycleOperableBy(d, it) {
		fail(w, http.StatusForbidden, "只能彻底删除自己删除的文件")
		return
	}
	if err := s.st.PurgeRecycleItem(id); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "purge-recycle", Target: it.Where + "/" + it.Name})
	ok(w, nil)
}

func recycleVisibleTo(d *store.Device, it store.RecycleInfo) bool {
	if d.Admin {
		return true
	}
	return store.RecycleOwnedBy(d.ID, d.Label(), it)
}

func recycleOperableBy(d *store.Device, it store.RecycleInfo) bool {
	if d.Admin {
		return true
	}
	return store.RecycleOwnedBy(d.ID, d.Label(), it)
}

// ---------------------------------------------------------------------------
// 小工具
// ---------------------------------------------------------------------------

func (s *Server) toProtoProject(p *store.Project, d *store.Device) proto.Project {
	sum := s.st.TaskSummaryOf(p.ID)
	return proto.Project{
		ID: p.ID, ShareID: p.ShareID, Name: p.Name, Dir: p.Dir, Type: p.Type,
		Categories: p.Categories, CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt,
		CanRename: canRenameProject(d, p),
		TaskDone:  sum.Done, TaskTotal: sum.Total, TaskCurrent: sum.Current, TaskState: sum.State,
	}
}

func activityWho(d *store.Device) string {
	if n := d.ShownName(); n != "" {
		return n
	}
	if d.Machine != "" {
		return d.Machine
	}
	return "未知"
}

func entryLogName(ref *store.FileRef) string {
	if ref.Name != "" && ref.Name != "." {
		return ref.Name
	}
	if ref.RelDir != "" {
		i := strings.LastIndex(ref.RelDir, "/")
		if i >= 0 {
			return ref.RelDir[i+1:]
		}
		return ref.RelDir
	}
	if ref.Category != "" {
		return ref.Category
	}
	return ref.Name
}

func (s *Server) noteFileActivity(ref *store.FileRef, d *store.Device, filename, action string) {
	if ref == nil || ref.IsScan() || ref.Project == nil {
		return
	}
	if filename == "" || filename == "." {
		filename = entryLogName(ref)
	}
	s.st.AppendProjectActivity(ref.Project.ID, store.FormatActivity(ref.Category, filename, activityWho(d), action))
}

func refTarget(ref *store.FileRef) string {
	if ref.IsScan() {
		if ref.ScanRel != "" {
			return ref.Share.Name + "/" + ref.ScanRel
		}
		return ref.Share.Name + "/" + ref.Name
	}
	parts := []string{ref.Share.Name, ref.Project.Name, ref.Category}
	if ref.RelDir != "" {
		parts = append(parts, ref.RelDir)
	}
	parts = append(parts, ref.Name)
	return strings.Join(parts, "/")
}

type zipItem struct {
	Rel  string
	Full string
	Size int64
}

func requestValues(r *http.Request) (url.Values, error) {
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		return r.Form, nil
	}
	return r.URL.Query(), nil
}

// writeStoredZip 先写出未压缩大小再流式打包。单个文件打不开则跳过。
func writeStoredZip(w http.ResponseWriter, name string, items []zipItem) (int64, error) {
	var declared int64
	for _, it := range items {
		if it.Size > 0 {
			declared += it.Size
		}
	}
	setAttachment(w, name)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set(proto.HeaderUncompressedSize, strconv.FormatInt(declared, 10))
	w.WriteHeader(http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	zw := zip.NewWriter(w)
	var wrote int64
	for _, it := range items {
		n, err := addStoredFile(zw, it)
		if err != nil {
			_ = zw.Close()
			return wrote, err
		}
		wrote += n
	}
	if err := zw.Close(); err != nil {
		return wrote, err
	}
	return wrote, nil
}

func addStoredFile(zw *zip.Writer, it zipItem) (int64, error) {
	src, err := os.Open(it.Full)
	if err != nil {
		return 0, nil
	}
	defer src.Close()
	name := strings.Trim(strings.ReplaceAll(it.Rel, "\\", "/"), "/")
	if name == "" || strings.Contains(name, "..") {
		return 0, nil
	}
	hdr := &zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Now()}
	dst, err := zw.CreateHeader(hdr)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(dst, src)
	return n, err
}

// setAttachment 设置下载文件名。中文名必须走 RFC 5987 的 filename*，
// 否则在部分客户端上会变成乱码或被截断。
func setAttachment(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Disposition", fmt.Sprintf(
		`attachment; filename="%s"; filename*=UTF-8''%s`,
		asciiFallback(name), url.PathEscape(name)))
}

// asciiFallback 老客户端读 filename= 时的退化名，非 ASCII 一律换成下划线。
func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "download"
	}
	return b.String()
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
