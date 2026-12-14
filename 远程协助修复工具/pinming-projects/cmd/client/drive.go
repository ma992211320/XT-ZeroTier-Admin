package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/drivesync"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/winsys"
)

// DriveSettingsView 设置页与「我的网盘」状态。
type DriveSettingsView struct {
	Folder              string            `json:"folder"`
	SyncOn              bool              `json:"syncOn"`
	Used                int64             `json:"used"`
	Quota               int64             `json:"quota"`
	Locks               []proto.DriveLock `json:"locks"`
	LoggedIn            bool              `json:"loggedIn"`
	Connected           bool              `json:"connected"`
	Message             string            `json:"message"`
	PendingDeleteLocal  int               `json:"pendingDeleteLocal"`
	PendingDeleteRemote int               `json:"pendingDeleteRemote"`
	DeletePaused        bool              `json:"deletePaused"`
}

// DriveSettings 当前网盘同步配置与远端占用。
func (a *App) DriveSettings() (v DriveSettingsView) {
	cfg := a.cli.Config()
	v = DriveSettingsView{
		Folder:    cfg.DriveFolder,
		SyncOn:    cfg.DriveSync,
		LoggedIn:  a.accountID() > 0,
		Connected: a.cli.Configured(),
		Quota:     10 << 30,
		Locks:     []proto.DriveLock{},
	}
	defer func() {
		if a.drive != nil {
			v.DeletePaused, v.PendingDeleteLocal, v.PendingDeleteRemote = a.drive.DeleteGuardStatus()
		}
	}()
	if !v.LoggedIn {
		v.Message = "请先登录本站账号后再使用网盘"
		return v
	}
	if !v.Connected {
		v.Message = "请先连接储存端"
		return v
	}
	if cfg.DriveSync && !a.driveBoundHere() {
		v.Message = "网盘同步绑定在「" + a.cli.ServerName(cfg.DriveServer) + "」，切回那台后自动继续。要改为同步这台，请先关掉同步再打开"
	}
	if err := a.errDriveOff(); err != nil {
		v.Message = err.Error()
		return v
	}
	list, err := a.cli.DriveList()
	if err != nil {
		v.Message = err.Error()
		return v
	}
	v.Used = list.Used
	if list.Quota > 0 {
		v.Quota = list.Quota
	}
	v.Locks = list.Locks
	return v
}

// PickDriveFolder 选本机同步目录。
func (a *App) PickDriveFolder() (string, error) {
	if !a.canSetDriveFolder() {
		return "", fmt.Errorf("请在已绑定的储存端标签管理网盘同步")
	}
	if a.ctx == nil {
		return "", fmt.Errorf("窗口未就绪")
	}
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "选择网盘同步目录",
	})
	if err != nil || dir == "" {
		return a.cli.Config().DriveFolder, err
	}
	if s := a.scanSync; s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, p := range s.profiles {
			if scanSyncDirsOverlap(dir, p.Config.LocalDir) {
				return "", fmt.Errorf("个人网盘与扫描同步需要使用不同的本机目录")
			}
		}
	}
	cfg := a.cli.Config()
	old := cfg.DriveFolder
	if err := a.cli.UpdateConfig(func(c *pmclient.Config) { c.DriveFolder = dir }); err != nil {
		return "", err
	}
	if a.drive != nil && !sameDriveFolder(old, dir) {
		a.drive.ResetState()
	}
	return dir, nil
}

func sameDriveFolder(a, b string) bool {
	return strings.ToLower(filepath.Clean(a)) == strings.ToLower(filepath.Clean(b))
}

// ClearDriveFolder 清掉本机同步目录并关闭双向同步。
// 不删除本机文件夹或远端网盘里的文件。
func (a *App) ClearDriveFolder() error {
	if !a.canSetDriveFolder() {
		return fmt.Errorf("请在已绑定的储存端标签管理网盘同步")
	}
	a.UnlockDriveAll()
	if a.drive != nil {
		a.drive.ResetState()
	}
	return a.cli.UpdateConfig(func(cfg *pmclient.Config) {
		cfg.DriveFolder = ""
		cfg.DriveSync = false
	})
}

// ConfirmDriveDeletes 一次性放行本轮被熔断的大批量删除。
func (a *App) ConfirmDriveDeletes() error {
	if a.drive == nil {
		return fmt.Errorf("同步未就绪")
	}
	a.drive.ConfirmDeletes()
	return nil
}

// SetDriveSync 开关同步。未登录或未选目录时拒绝开启。
func (a *App) SetDriveSync(on bool) error {
	if !a.canSetDriveFolder() {
		return fmt.Errorf("请在已绑定的储存端标签管理网盘同步")
	}
	if on {
		if err := a.errDriveOff(); err != nil {
			return err
		}
		if a.accountID() <= 0 {
			return fmt.Errorf("请先登录本站账号后再开启同步")
		}
		if !a.cli.Configured() {
			return fmt.Errorf("请先连接储存端")
		}
		if strings.TrimSpace(a.cli.Config().DriveFolder) == "" {
			return fmt.Errorf("请先选择本机同步目录")
		}
		a.pushAccountProfile()
	} else {
		a.UnlockDriveAll()
	}
	key := a.cli.ServerKey()
	return a.cli.UpdateConfig(func(cfg *pmclient.Config) {
		cfg.DriveSync = on
		if on {
			cfg.DriveServer = key
		}
	})
}

func (a *App) canSetDriveFolder() bool {
	if a.tabManager == nil {
		return true
	}
	owner := a.tabManager.app.cli.Config().DriveServer
	if owner == "" {
		return a.legacyPlaceOwner()
	}
	return owner == a.cli.ServerKey()
}

// DriveList 远端网盘清单。
func (a *App) DriveList() (proto.DriveListResp, error) {
	if err := a.errDriveOff(); err != nil {
		return proto.DriveListResp{}, err
	}
	if a.accountID() <= 0 {
		return proto.DriveListResp{}, fmt.Errorf("请先登录本站账号后再使用网盘")
	}
	a.pushAccountProfile()
	return a.cli.DriveList()
}

// DriveDelete 删远端文件或文件夹。
func (a *App) DriveDelete(path string) error {
	if err := a.errDriveOff(); err != nil {
		return err
	}
	return a.cli.DriveDelete(path)
}

// DriveMkdir 在网盘当前层建文件夹。
func (a *App) DriveMkdir(path string) error {
	if err := a.errDriveOff(); err != nil {
		return err
	}
	return a.cli.DriveMkdir(path)
}

// DriveDownloadFiles 下载网盘文件到用户选的目录。
func (a *App) DriveDownloadFiles(paths []string) (int, error) {
	if err := a.errDriveOff(); err != nil {
		return 0, err
	}
	if len(paths) == 0 {
		return 0, fmt.Errorf("没有选中文件")
	}
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return 0, err
	}
	for i, path := range paths {
		if a.q.Add(pmclient.Task{Kind: "drivedl", Name: filepath.Base(path), LocalPath: dir, DrivePath: path}) == "" {
			return i, pmclient.ErrQueueClosed
		}
	}
	return len(paths), nil
}

// PickDriveUploadFiles 选本机文件上传到网盘。
func (a *App) PickDriveUploadFiles() ([]string, error) {
	if a.ctx == nil {
		return nil, fmt.Errorf("窗口未就绪")
	}
	return wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "上传到我的网盘",
	})
}

// DriveUploadFiles 把本机文件传到网盘（相对路径用文件名，或带前缀）。
func (a *App) DriveUploadFiles(paths []string, prefix string) (int, error) {
	if err := a.errDriveOff(); err != nil {
		return 0, err
	}
	n := 0
	prefix = strings.Trim(strings.ReplaceAll(prefix, "\\", "/"), "/")
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		rel := driveJoinRel(prefix, filepath.Base(p))
		if a.q.Add(pmclient.Task{Kind: "driveup", Name: filepath.Base(p), LocalPath: p, DrivePath: rel}) == "" {
			return n, pmclient.ErrQueueClosed
		}
		n++
	}
	return n, nil
}

// PickDriveUploadDir 选本机文件夹，按相对路径传到网盘当前层。
func (a *App) PickDriveUploadDir(prefix string) (int, error) {
	if err := a.errDriveOff(); err != nil {
		return 0, err
	}
	if a.ctx == nil {
		return 0, fmt.Errorf("窗口未就绪")
	}
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title: "上传文件夹到我的网盘",
	})
	if err != nil || dir == "" {
		return 0, err
	}
	files, dirs, err := pmclient.ExpandUploads([]string{dir})
	if err != nil {
		return 0, err
	}
	for _, d := range dirs {
		rel := driveJoinRel(prefix, d)
		if rel == "" {
			continue
		}
		if err := a.cli.DriveMkdir(rel); err != nil {
			return 0, err
		}
	}
	n := 0
	for _, f := range files {
		rel := driveJoinRel(prefix, f.RelDir, filepath.Base(f.Path))
		if a.q.Add(pmclient.Task{Kind: "driveup", Name: filepath.Base(f.Path), LocalPath: f.Path, DrivePath: rel}) == "" {
			return n, pmclient.ErrQueueClosed
		}
		n++
	}
	if n == 0 && len(dirs) > 0 {
		return -1, nil
	}
	return n, nil
}

func driveJoinRel(parts ...string) string {
	var segs []string
	for _, p := range parts {
		p = strings.ReplaceAll(p, `\`, "/")
		for _, s := range strings.Split(p, "/") {
			s = strings.TrimSpace(s)
			if s == "" || s == "." || s == ".." {
				continue
			}
			segs = append(segs, s)
		}
	}
	return strings.Join(segs, "/")
}

// DriveOpen 先锁后开。占不到锁则只提示、不打开。
func (a *App) DriveOpen(path string) error {
	if err := a.errDriveOff(); err != nil {
		return err
	}
	path = strings.Trim(strings.ReplaceAll(path, "\\", "/"), "/")
	if path == "" {
		return fmt.Errorf("缺少文件")
	}
	if a.accountID() <= 0 {
		return fmt.Errorf("请先登录本站账号后再使用网盘")
	}
	locked := false
	if drivesync.IsOffice(path) {
		if _, err := a.cli.DriveLock(path); err != nil {
			return err
		}
		a.trackDriveLock(path)
		locked = true
	}
	local, err := a.ensureDriveLocal(path)
	if err != nil {
		if locked {
			_ = a.cli.DriveUnlock(path)
			a.lockMu.Lock()
			delete(a.locked, path)
			a.lockMu.Unlock()
		}
		return err
	}
	return winsys.OpenFile(local)
}

func (a *App) ensureDriveLocal(rel string) (string, error) {
	folder := strings.TrimSpace(a.cli.Config().DriveFolder)
	if folder != "" {
		dest := filepath.Join(folder, filepath.FromSlash(rel))
		if fi, err := os.Stat(dest); err == nil && !fi.IsDir() {
			return dest, nil
		}
		if err := a.cli.DownloadDriveOverwrite(a.workerContext(), rel, dest); err != nil {
			return "", err
		}
		return dest, nil
	}
	name := filepath.Base(rel)
	dir := a.previewCacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, name)
	if err := a.cli.DownloadDriveOverwrite(a.workerContext(), rel, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func (a *App) trackDriveLock(path string) {
	a.lockMu.Lock()
	if a.locked == nil {
		a.locked = map[string]bool{}
	}
	a.locked[path] = true
	a.lockMu.Unlock()
	a.hbOnce.Do(func() { go a.driveHeartbeatLoop() })
}

func (a *App) driveHeartbeatLoop() {
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.workerContext().Done():
			return
		case <-t.C:
		}
		a.lockMu.Lock()
		paths := make([]string, 0, len(a.locked))
		for p := range a.locked {
			paths = append(paths, p)
		}
		a.lockMu.Unlock()
		if len(paths) == 0 {
			continue
		}
		for _, p := range paths {
			if err := a.cli.DriveHeartbeat(p); err != nil {
				a.lockMu.Lock()
				delete(a.locked, p)
				a.lockMu.Unlock()
			}
		}
	}
}

// UnlockDriveAll 退出或停同步时释放本机占的锁。
func (a *App) UnlockDriveAll() {
	a.lockMu.Lock()
	paths := make([]string, 0, len(a.locked))
	for p := range a.locked {
		paths = append(paths, p)
	}
	a.locked = map[string]bool{}
	a.lockMu.Unlock()
	for _, p := range paths {
		_ = a.cli.DriveUnlock(p)
	}
	if a.drive != nil {
		a.drive.UnlockHeld()
	}
}
