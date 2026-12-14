package drivesync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/pmclient"
)

// Hooks 由用户端注入：账号、目录、通知。
type Hooks struct {
	AccountID func() int
	Folder    func() string
	Enabled   func() bool
	DeviceID  func() string
	OnNotify  func(msg string, err bool)
}

// Engine 每 5 秒对齐一次。
type Engine struct {
	cli   *pmclient.Client
	hooks Hooks

	mu            sync.Mutex
	cancel        context.CancelFunc
	running       bool
	hashCache     map[string]localStat
	warned        map[string]time.Time
	officeTry     map[string]time.Time
	heldOffice    map[string]bool
	confirmOnce   bool
	deletePaused  bool
	pendingLocal  int
	pendingRemote int
	trashPurged   string
}

// New 建同步引擎。
func New(cli *pmclient.Client, hooks Hooks) *Engine {
	return &Engine{
		cli:        cli,
		hooks:      hooks,
		hashCache:  map[string]localStat{},
		warned:     map[string]time.Time{},
		officeTry:  map[string]time.Time{},
		heldOffice: map[string]bool{},
	}
}

func (e *Engine) notify(msg string, err bool) {
	if e.hooks.OnNotify != nil {
		e.hooks.OnNotify(msg, err)
	}
}

func (e *Engine) accountID() int {
	if e.hooks.AccountID == nil {
		return 0
	}
	return e.hooks.AccountID()
}

func (e *Engine) folder() string {
	if e.hooks.Folder == nil {
		return ""
	}
	return e.hooks.Folder()
}

func (e *Engine) enabled() bool {
	return e.hooks.Enabled != nil && e.hooks.Enabled()
}

func (e *Engine) deviceID() string {
	if e.hooks.DeviceID == nil {
		return ""
	}
	return e.hooks.DeviceID()
}

// Start 后台轮询。重复调用只保留一份。
func (e *Engine) Start() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.running = true
	go e.loop(ctx)
}

// Stop 停轮询。
func (e *Engine) Stop() {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return
	}
	e.cancel()
	e.running = false
	e.mu.Unlock()
	e.UnlockHeld()
}

// ResetState 清内存缓存并删基线，换目录、清除同步目录或登出时调用。
// 下一轮按首次同步处理：只传/下，不按旧基线删。
func (e *Engine) ResetState() {
	e.UnlockHeld()
	e.mu.Lock()
	e.hashCache = map[string]localStat{}
	e.warned = map[string]time.Time{}
	e.officeTry = map[string]time.Time{}
	e.confirmOnce = false
	e.deletePaused = false
	e.pendingLocal = 0
	e.pendingRemote = 0
	e.trashPurged = ""
	e.mu.Unlock()
	_ = os.Remove(baselinePath())
}

// ConfirmDeletes 下一轮跳过删除熔断，执行完后自动清掉。
func (e *Engine) ConfirmDeletes() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.confirmOnce = true
}

// DeleteGuardStatus 设置页展示待确认的删除数量。
func (e *Engine) DeleteGuardStatus() (paused bool, local, remote int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.deletePaused, e.pendingLocal, e.pendingRemote
}

// UnlockHeld 释放引擎因 ~$ 占到的锁。
func (e *Engine) UnlockHeld() {
	e.mu.Lock()
	paths := make([]string, 0, len(e.heldOffice))
	for p := range e.heldOffice {
		paths = append(paths, p)
	}
	e.heldOffice = map[string]bool{}
	e.mu.Unlock()
	for _, p := range paths {
		if e.cli != nil {
			_ = e.cli.DriveUnlock(p)
		}
	}
}

func (e *Engine) loop(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	e.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.Tick(ctx)
		}
	}
}

// Tick 扫一轮。供测试直接调用。
func (e *Engine) Tick(ctx context.Context) {
	if !e.enabled() {
		return
	}
	if e.accountID() <= 0 {
		return
	}
	if e.cli == nil || !e.cli.Configured() {
		return
	}
	root := e.folder()
	if root == "" {
		return
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		e.notify("网盘同步目录不可用，请在设置里重新选择", true)
		return
	}

	e.watchOfficeLocks()
	e.releaseClosedOfficeLocks()
	e.beatHeldOffice()
	e.maybePurgeTrash(root)

	local, cache, unread, err := ScanLocal(root, e.hashCache)
	if err != nil {
		e.warnOnce("本机扫描", "失败，本轮已放弃（不会当作删除）："+err.Error())
		return
	}
	e.hashCache = cache

	remoteList, err := e.cli.DriveList()
	if err != nil {
		e.notify(err.Error(), true)
		return
	}
	var remoteDirs []string
	remote := make([]RemoteFile, 0, len(remoteList.Files))
	for _, f := range remoteList.Files {
		if f.IsDir {
			remoteDirs = append(remoteDirs, f.Path)
			continue
		}
		rf := RemoteFile{Path: f.Path, Hash: f.SHA256, Size: f.Size}
		if f.Lock != nil {
			rf.LockDevice = f.Lock.DeviceID
		}
		remote = append(remote, rf)
	}
	if err := EnsureRemoteDirs(root, remoteDirs); err != nil {
		e.notify("创建网盘文件夹失败："+err.Error(), true)
	}

	acct := e.accountID()
	base := loadBaseline(acct, root)
	base.AccountID = acct
	base.Folder = root
	decisions := Plan(local, remote, base.Files, e.deviceID(), unread)

	e.mu.Lock()
	confirmed := e.confirmOnce
	e.mu.Unlock()
	decisions, paused, pendL, pendR := GuardDeletes(decisions, len(base.Files), len(remote) == 0, confirmed)
	e.mu.Lock()
	e.deletePaused = paused
	e.pendingLocal = pendL
	e.pendingRemote = pendR
	e.mu.Unlock()
	if paused {
		e.warnOnce("网盘同步", "检测到大量删除已暂停，请到设置里确认")
	}

	lm := map[string]LocalFile{}
	for _, f := range local {
		lm[f.Path] = f
	}
	changed := false
	for _, d := range decisions {
		if ctx.Err() != nil {
			return
		}
		switch d.Action {
		case ActUpload:
			lf := lm[d.Path]
			if lf.Path == "" {
				continue
			}
			if err := e.cli.UploadDriveFile(ctx, filepath.Join(root, filepath.FromSlash(d.Path)), d.Path, "drive-"+d.Path, nil); err != nil {
				e.warnOnce(d.Path, "上传失败："+err.Error())
				continue
			}
			base.Files[d.Path] = lf.Hash
			changed = true
		case ActDownload:
			dest := filepath.Join(root, filepath.FromSlash(d.Path))
			if err := e.cli.DownloadDriveOverwrite(ctx, d.Path, dest); err != nil {
				e.warnOnce(d.Path, "下载失败："+err.Error())
				continue
			}
			if h, err := shaFile(dest); err == nil {
				base.Files[d.Path] = h
				changed = true
			}
		case ActDeleteLocal:
			if err := TrashMove(root, d.Path); err != nil {
				e.warnOnce(d.Path, "移入本地垃圾箱失败："+err.Error())
				continue
			}
			delete(base.Files, d.Path)
			changed = true
		case ActDeleteRemote:
			if err := e.cli.DriveDelete(d.Path); err != nil {
				e.warnOnce(d.Path, "删除远端失败："+err.Error())
				continue
			}
			delete(base.Files, d.Path)
			changed = true
		case ActConflict:
			e.warnOnce(d.Path, d.Reason)
		case ActSkip:
			if d.Reason != "" {
				e.warnOnce(d.Path, d.Reason)
			} else if lf, ok := lm[d.Path]; ok {
				base.Files[d.Path] = lf.Hash
				changed = true
			}
		}
	}
	if confirmed {
		e.mu.Lock()
		e.confirmOnce = false
		e.deletePaused = false
		e.pendingLocal = 0
		e.pendingRemote = 0
		e.mu.Unlock()
	}
	if changed {
		saveBaseline(base)
	}
}

func (e *Engine) maybePurgeTrash(root string) {
	key := folderKey(root)
	e.mu.Lock()
	if e.trashPurged == key {
		e.mu.Unlock()
		return
	}
	e.trashPurged = key
	e.mu.Unlock()
	PurgeOldTrash(root)
}

func (e *Engine) warnOnce(path, reason string) {
	e.mu.Lock()
	last := e.warned[path+reason]
	if time.Since(last) < 2*time.Minute {
		e.mu.Unlock()
		return
	}
	e.warned[path+reason] = time.Now()
	e.mu.Unlock()
	e.notify("「"+path+"」"+reason, true)
}

func (e *Engine) watchOfficeLocks() {
	root := e.folder()
	targets := FindOfficeLockTargets(root)
	now := time.Now()
	for _, rel := range targets {
		e.mu.Lock()
		last := e.officeTry[rel]
		if now.Sub(last) < 30*time.Second {
			e.mu.Unlock()
			continue
		}
		e.officeTry[rel] = now
		e.mu.Unlock()
		if _, err := e.cli.DriveLock(rel); err != nil {
			e.notify("请勿保存「"+rel+"」，另一台正在编辑："+err.Error(), true)
			continue
		}
		e.mu.Lock()
		e.heldOffice[rel] = true
		e.mu.Unlock()
	}
}

func (e *Engine) releaseClosedOfficeLocks() {
	root := e.folder()
	active := map[string]bool{}
	for _, rel := range FindOfficeLockTargets(root) {
		active[rel] = true
	}
	e.mu.Lock()
	var drop []string
	for rel := range e.heldOffice {
		if !active[rel] {
			drop = append(drop, rel)
		}
	}
	e.mu.Unlock()
	for _, rel := range drop {
		_ = e.cli.DriveUnlock(rel)
		e.mu.Lock()
		delete(e.heldOffice, rel)
		e.mu.Unlock()
	}
}

func (e *Engine) beatHeldOffice() {
	e.mu.Lock()
	paths := make([]string, 0, len(e.heldOffice))
	for p := range e.heldOffice {
		paths = append(paths, p)
	}
	e.mu.Unlock()
	for _, p := range paths {
		if err := e.cli.DriveHeartbeat(p); err != nil {
			e.mu.Lock()
			delete(e.heldOffice, p)
			e.mu.Unlock()
		}
	}
}

type baselineFile struct {
	AccountID int               `json:"accountId"`
	Folder    string            `json:"folder"`
	Files     map[string]string `json:"files"`
}

func baselinePath() string {
	return filepath.Join(filepath.Dir(pmclient.ConfigPath()), "drive-baseline.json")
}

func folderKey(folder string) string {
	return strings.ToLower(filepath.Clean(folder))
}

func loadBaseline(accountID int, folder string) baselineFile {
	empty := baselineFile{Files: map[string]string{}}
	b, err := os.ReadFile(baselinePath())
	if err != nil {
		return empty
	}
	var f baselineFile
	if json.Unmarshal(b, &f) != nil || f.Files == nil {
		return empty
	}
	if f.AccountID != accountID || folderKey(f.Folder) != folderKey(folder) {
		return empty
	}
	return f
}

func saveBaseline(f baselineFile) {
	if f.Files == nil {
		f.Files = map[string]string{}
	}
	f.Folder = filepath.Clean(f.Folder)
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return
	}
	path := baselinePath()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}
