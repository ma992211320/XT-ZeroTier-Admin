package srv

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func (s *Server) requireDriveAccount(d *store.Device) (int, error) {
	if !s.st.Settings().DriveOn() {
		return 0, store.ErrDriveDisabled
	}
	id := d.VerifiedAccountID()
	if id <= 0 {
		return 0, store.ErrDriveNoAccount
	}
	return id, nil
}

func toProtoDriveLock(l store.DriveLock) proto.DriveLock {
	return proto.DriveLock{
		Path: l.Path, AccountID: l.AccountID, DeviceID: l.DeviceID,
		Machine: l.Machine, Name: l.Name, LastBeat: l.LastBeat,
	}
}

func (s *Server) handleDriveList(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	files, err := s.st.ListDrive(accountID)
	if err != nil {
		failErr(w, err)
		return
	}
	used, _, err := s.st.DriveCurrentBytes(accountID)
	if err != nil {
		failErr(w, err)
		return
	}
	out := make([]proto.DriveFile, 0, len(files))
	var locks []proto.DriveLock
	seen := map[string]bool{}
	for _, f := range files {
		item := proto.DriveFile{Path: f.Path, Size: f.Size, SHA256: f.SHA256, MTime: f.MTime, IsDir: f.IsDir}
		if f.Lock != nil {
			lk := toProtoDriveLock(*f.Lock)
			item.Lock = &lk
			if !seen[lk.Path] {
				locks = append(locks, lk)
				seen[lk.Path] = true
			}
		}
		out = append(out, item)
	}
	if locks == nil {
		locks = []proto.DriveLock{}
	}
	ok(w, proto.DriveListResp{Files: out, Used: used, Quota: s.st.DriveQuotaFor(accountID), Locks: locks})
}

func (s *Server) handleDriveUploadInit(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DriveUploadInitReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	id, chunks, received, skipped, err := s.st.InitDriveUploadSum(d.ID, accountID, req.Path, req.Size, req.SHA256)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, proto.UploadInitResp{
		UploadID: id, ChunkSize: store.ChunkSize, Chunks: chunks, Received: received, Skipped: skipped,
	})
}

func (s *Server) handleDriveUploadDone(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req struct {
		UploadID string `json:"uploadId"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if d.ID != adminDevice.ID { // 只放行储存端本机；管理者设备的 Admin 是提权副本，仍要核对
		if err := s.st.CheckUploadOwner(req.UploadID, d.ID); err != nil {
			failErr(w, err)
			return
		}
	}
	assembled, dest, rel, gotID, err := s.st.AssembleDriveUpload(req.UploadID)
	if err != nil {
		failErr(w, err)
		return
	}
	if gotID != accountID {
		fail(w, http.StatusForbidden, "不能写入他人网盘")
		return
	}
	verdict := s.ins.InspectFile(assembled, filepath.Base(rel))
	if !verdict.OK {
		_ = s.st.RejectUpload(req.UploadID, verdict.Reason)
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
			Action: "drive-upload-blocked", Target: rel, Result: verdict.Reason})
		fail(w, http.StatusForbidden, verdict.Reason)
		return
	}
	name, archived, err := s.st.CommitDriveUpload(req.UploadID)
	if err != nil {
		failErr(w, err)
		return
	}
	size := int64(0)
	if dest != "" {
		if fi, e := os.Stat(dest); e == nil {
			size = fi.Size()
		}
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-upload", Target: name, Bytes: size})
	ok(w, proto.UploadDoneResp{OK: true, Name: filepath.Base(name), Archived: archived})
}

func (s *Server) handleDriveDownload(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	full, rel, err := s.st.DriveAbs(accountID, r.URL.Query().Get("path"))
	if err != nil {
		failErr(w, err)
		return
	}
	fi, err := os.Stat(full)
	if err != nil {
		fail(w, http.StatusNotFound, "文件已不存在")
		return
	}
	if fi.IsDir() {
		fail(w, http.StatusBadRequest, "这是文件夹，不能当文件下载")
		return
	}
	f, err := os.Open(full)
	if err != nil {
		fail(w, http.StatusNotFound, "文件已不存在")
		return
	}
	defer f.Close()
	setAttachment(w, filepath.Base(rel))
	http.ServeContent(w, r, filepath.Base(rel), fi.ModTime(), f)
	if r.Header.Get("Range") == "" {
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
			Action: "drive-download", Target: rel, Bytes: fi.Size()})
	}
}

func (s *Server) handleDriveMkdir(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DrivePathReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.MkdirDrive(accountID, req.Path); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-mkdir", Target: req.Path})
	ok(w, nil)
}

func (s *Server) handleDriveDelete(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DrivePathReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.DeleteDrive(accountID, req.Path, d.Label()); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-delete", Target: req.Path})
	ok(w, nil)
}

func (s *Server) handleDriveLock(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DrivePathReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	lk, err := s.st.LockDrive(accountID, req.Path, d.ID, d.Machine, d.ShownName())
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, toProtoDriveLock(lk))
}

func (s *Server) handleDriveHeartbeat(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DrivePathReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	lk, err := s.st.HeartbeatDrive(accountID, req.Path, d.ID)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, toProtoDriveLock(lk))
}

func (s *Server) handleDriveUnlock(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DrivePathReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.UnlockDrive(accountID, req.Path, d.ID, false); err != nil {
		failErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) handleDriveVersions(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	vers, err := s.st.ListDriveVersions(accountID, r.URL.Query().Get("path"))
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

func (s *Server) handleDriveRestore(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.DriveRestoreReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	gotID, rel, _, err := s.st.DriveVersionPath(req.VersionID)
	if err != nil {
		failErr(w, err)
		return
	}
	if gotID != accountID {
		fail(w, http.StatusForbidden, "不能还原他人网盘")
		return
	}
	if err := s.st.RestoreDriveVersion(req.VersionID); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-restore", Target: rel})
	ok(w, nil)
}

func (s *Server) handleDriveVersionDownload(w http.ResponseWriter, r *http.Request, d *store.Device) {
	accountID, err := s.requireDriveAccount(d)
	if err != nil {
		failErr(w, err)
		return
	}
	gotID, rel, path, err := s.st.DriveVersionPath(r.URL.Query().Get("v"))
	if err != nil {
		failErr(w, err)
		return
	}
	if gotID != accountID {
		fail(w, http.StatusForbidden, "不能下载他人网盘")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, "历史版本已不存在")
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	setAttachment(w, "历史版本_"+filepath.Base(rel))
	http.ServeContent(w, r, filepath.Base(rel), fi.ModTime(), f)
}

func (s *Server) handleAdminDrive(w http.ResponseWriter, _ *http.Request, _ *store.Device) {
	ov := s.st.AdminDriveOverview()
	users := make([]proto.DriveUserStat, 0, len(ov.Users))
	for _, u := range ov.Users {
		locks := make([]proto.DriveLock, 0, len(u.Locks))
		for _, l := range u.Locks {
			locks = append(locks, toProtoDriveLock(l))
		}
		users = append(users, proto.DriveUserStat{
			AccountID: u.AccountID, Name: u.Name, FileCount: u.FileCount,
			CurrentBytes: u.CurrentBytes, VersionBytes: u.VersionBytes,
			RecycleBytes: u.RecycleBytes, Quota: u.Quota, Locks: locks,
		})
	}
	ok(w, proto.DriveAdminOverview{Quota: ov.Quota, Enabled: s.st.Settings().DriveOn(), Users: users})
}

func (s *Server) handleAdminDriveUnlock(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.DriveAdminUnlockReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.UnlockDrive(req.AccountID, req.Path, "", true); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-admin-unlock", Target: req.Path})
	ok(w, nil)
}

func (s *Server) handleAdminDriveQuota(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.DriveAdminQuotaReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if req.AccountID > 0 && req.QuotaGB == nil {
		if err := s.st.SetDriveQuota(req.AccountID, 0, true); err != nil {
			failErr(w, err)
			return
		}
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
			Action: "drive-quota-clear", Target: strconv.Itoa(req.AccountID)})
		ok(w, nil)
		return
	}
	if req.QuotaGB == nil {
		fail(w, http.StatusBadRequest, "请填写配额")
		return
	}
	n, err := store.DriveQuotaBytesFromGB(*req.QuotaGB)
	if err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.SetDriveQuota(req.AccountID, n, false); err != nil {
		failErr(w, err)
		return
	}
	target := "default"
	if req.AccountID > 0 {
		target = strconv.Itoa(req.AccountID)
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-quota", Target: target})
	ok(w, nil)
}

func (s *Server) handleAdminDrivePurgeRecycle(w http.ResponseWriter, r *http.Request, d *store.Device) {
	var req proto.DriveAdminPurgeRecycleReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.PurgeDriveRecycle(req.AccountID); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: d.Label(), IP: clientIP(r),
		Action: "drive-purge-recycle", Target: strconv.Itoa(req.AccountID)})
	ok(w, nil)
}
