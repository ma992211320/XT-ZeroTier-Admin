package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"log"
	"time"

	"pinming-projects/internal/aclweb"
	"pinming-projects/internal/license"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

func (rt *Runtime) requestAclSync() {
	rt.aclSoonMu.Lock()
	defer rt.aclSoonMu.Unlock()
	if rt.aclSoon != nil {
		rt.aclSoon.Stop()
	}
	rt.aclSoon = time.AfterFunc(time.Second, func() {
		rt.runAclSyncOnce()
	})
}

func (rt *Runtime) runAclSyncOnce() {
	if !rt.aclSyncMu.TryLock() {
		// 正在同步的那一轮可能已经错过刚下发的指令，做完再来一轮
		rt.aclAgain.Store(true)
		return
	}
	rt.aclSyncLocked()
	rt.aclSyncMu.Unlock()
	if rt.aclAgain.Swap(false) {
		rt.runAclSyncOnce()
	}
}

func (rt *Runtime) aclSyncLocked() {
	f, err := license.Load(rt.st.Root())
	if err != nil || f == nil || f.RefreshToken == "" || f.InstallID == "" {
		return
	}
	applied := []int{}
	rejected := []panel.AclReject{}
	for round := 0; round < 2; round++ {
		shares, devices := rt.snapshotAcl()
		res, err := panel.New(rt.panelBase()).AclSyncWith(f.InstallID, f.RefreshToken, shares, devices, applied, rejected, rt.syncExtra())
		if err != nil {
			if panel.IsNotFound(err) {
				return
			}
			log.Printf("网站用户授权同步失败: %v", err)
			return
		}
		rt.noteProjectsHash(res)
		if res != nil && res.UpdateNow {
			go rt.remoteUpdate()
		}
		if res == nil || len(res.Commands) == 0 {
			return
		}
		applied = applied[:0]
		rejected = rejected[:0]
		for _, cmd := range res.Commands {
			var err error
			if aclweb.IsAdminAction(cmd.Action) {
				err = aclweb.ApplyAdmin(rt.st, rt.srv, cmd.Action, cmd.Payload)
			} else {
				err = aclweb.Apply(rt.st, cmd.DeviceID, cmd.Action, cmd.Payload)
			}
			if err != nil {
				rejected = append(rejected, panel.AclReject{ID: cmd.ID, Reason: err.Error()})
				continue
			}
			applied = append(applied, cmd.ID)
			rt.st.Audit(store.AuditEntry{
				Who:    "网站",
				Action: "web-" + cmd.Action,
				Target: cmd.DeviceID,
			})
		}
	}
	if len(applied) > 0 || len(rejected) > 0 {
		shares, devices := rt.snapshotAcl()
		res, err := panel.New(rt.panelBase()).AclSyncWith(f.InstallID, f.RefreshToken, shares, devices, applied, rejected, rt.syncExtra())
		if err != nil && !panel.IsNotFound(err) {
			log.Printf("网站用户授权回执失败: %v", err)
		}
		rt.noteProjectsHash(res)
	}
}

// aclWaitLoop 和网站挂着长连接：网站上批准、改权限、改共享和项目时马上叫醒这里去同步，
// 不用等下一轮 15 秒。网站还不支持（404）时隔 5 分钟再试，平时照旧靠 15 秒一轮兜底。
func (rt *Runtime) aclWaitLoop() {
	var cursor int64 = -1
	fails := 0
	for {
		pause := time.Duration(0)
		f, err := license.Load(rt.st.Root())
		if err != nil || f == nil || f.RefreshToken == "" || f.InstallID == "" {
			pause = time.Minute
		} else {
			wake, next, err := panel.New(rt.panelBase()).AclWait(f.InstallID, f.RefreshToken, cursor)
			switch {
			case err == nil:
				fails = 0
				if wake && cursor >= 0 {
					rt.runAclSyncOnce()
					go rt.runCloudSyncOnce()
				}
				cursor = next
			case panel.IsNotFound(err):
				pause = 5 * time.Minute
			default:
				fails++
				pause = time.Duration(min(fails, 6)) * 5 * time.Second
			}
		}
		if pause > 0 {
			select {
			case <-rt.stop:
				return
			case <-time.After(pause):
			}
			continue
		}
		select {
		case <-rt.stop:
			return
		default:
		}
	}
}

// noteProjectsHash 记下网站存着的项目清单摘要，一样的话下次不再传整份。
func (rt *Runtime) noteProjectsHash(res *panel.AclSyncResult) {
	if res == nil {
		return
	}
	rt.updMu.Lock()
	rt.projHashWeb = res.ProjectsHash
	rt.updMu.Unlock()
}

// syncExtra 随授权同步上报：储存端版本、最近一次远程更新的结果、机主和副管理员、
// 项目清单（和网站存着的一样时只报摘要）。
func (rt *Runtime) syncExtra() map[string]any {
	settings := rt.st.Settings()
	deputies := settings.DeputyAccountIDs
	if deputies == nil {
		deputies = []int{}
	}
	projects := []panel.AclProjectSnap{}
	for _, p := range rt.srv.AdminProjects() {
		projects = append(projects, panel.AclProjectSnap{
			ID: p.ID, ShareID: p.ShareID, Name: p.Name, Type: p.Type,
			CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt,
			TaskDone: p.TaskDone, TaskTotal: p.TaskTotal, TaskNow: p.TaskCurrent,
		})
	}
	b, _ := json.Marshal(projects)
	sum := sha1.Sum(b)
	hash := hex.EncodeToString(sum[:])

	network := storageHostNetwork(winsys.ZeroTierAddrs())
	rt.updMu.Lock()
	defer rt.updMu.Unlock()
	out := map[string]any{
		"storage_version":    AppVersion,
		"host_network":       network,
		"update_note":        rt.updNote,
		"owner_account_id":   settings.OwnerAccountID,
		"deputy_account_ids": deputies,
		"projects_hash":      hash,
	}
	if hash != rt.projHashWeb {
		out["projects"] = projects
	}
	return out
}

// setUpdateNote 记下远程更新走到哪一步，下次同步报给网站。
func (rt *Runtime) setUpdateNote(s string) {
	rt.updMu.Lock()
	rt.updNote = time.Now().Format("01-02 15:04 ") + s
	rt.updMu.Unlock()
	log.Printf("远程更新: %s", s)
	rt.requestAclSync()
}

func (rt *Runtime) snapshotAcl() ([]panel.AclShareSnap, []panel.AclDeviceSnap) {
	shares := []panel.AclShareSnap{}
	for _, sh := range rt.st.ListShares() {
		kind := sh.Kind
		if kind == "" {
			kind = store.ShareKindProject
		}
		snap := panel.AclShareSnap{
			ID: sh.ID, Name: sh.Name, Kind: kind, Sort: sh.Sort,
			Dir: sh.Dir, Categories: sh.Categories, Types: sh.Types,
			KeepVer: sh.KeepVer, NoCreate: sh.NoCreate, ExternalPath: sh.ExternalPath,
			Projects: len(rt.st.ListProjects(sh.ID)),
		}
		if snap.Categories == nil {
			snap.Categories = []string{}
		}
		if snap.Types == nil {
			snap.Types = []string{}
		}
		shares = append(shares, snap)
	}
	settings := rt.st.Settings()
	devices := []panel.AclDeviceSnap{}
	for _, d := range rt.st.ListDevices() {
		perms := map[string]panel.AclPermSnap{}
		for id, p := range d.Perms {
			perms[id] = panel.AclPermSnap{Download: p.Download, Upload: p.Upload, Delete: p.Delete, Move: p.Move, Cloud: p.Cloud}
		}
		// 按实际生效的权限上报：机主、副管理员（和旧「管理员」设备）不逐个勾选也全放行，
		// 不这样后来新建的共享在云端看不到
		acc := d.VerifiedAccountID()
		if d.Admin || acc > 0 && (acc == settings.OwnerAccountID || settings.IsDeputy(acc)) {
			for _, sh := range shares {
				perms[sh.ID] = panel.AclPermSnap{Download: true, Upload: true, Delete: true, Move: true, Cloud: true}
			}
		}
		devices = append(devices, panel.AclDeviceSnap{
			ID: d.ID, Machine: d.Machine, User: d.User, IP: d.IP,
			AccountID: d.VerifiedAccountID(), AccountName: d.AccountName,
			Status: d.Status, Perms: perms,
			CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt, ClientVersion: d.ClientVersion,
		})
	}
	return shares, devices
}
