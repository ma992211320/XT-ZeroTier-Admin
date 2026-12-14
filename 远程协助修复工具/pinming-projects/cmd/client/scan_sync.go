package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/scansync"
)

const scanSyncInterval = 2 * time.Minute

type scanSyncScope struct {
	Account int    `json:"account"`
	Server  string `json:"server"`
}

type scanSyncProfile struct {
	Scope   scanSyncScope   `json:"scope"`
	ShareID string          `json:"shareId"`
	Name    string          `json:"name"`
	Config  scansync.Config `json:"config"`
}

type ScanSyncShareView struct {
	ShareID     string          `json:"shareId"`
	Name        string          `json:"name"`
	LocalRoot   string          `json:"localRoot"`
	KeepDeleted bool            `json:"keepDeleted"`
	Folders     map[string]bool `json:"folders"`
	Files       map[string]bool `json:"files"`
	Running     bool            `json:"running"`
	LastSync    string          `json:"lastSync,omitempty"`
	Error       string          `json:"error,omitempty"`
	Notice      string          `json:"notice,omitempty"`
	Downloaded  int             `json:"downloaded"`
	Removed     int             `json:"removed"`
	Conflicts   int             `json:"conflicts"`
}

type scanSyncProfiles struct {
	mu       sync.Mutex
	dir      string
	profiles []scanSyncProfile
	loadErr  error
	status   map[string]ScanSyncShareView
}

type scanSyncState struct {
	*scanSyncProfiles
	wake   chan struct{}
	stop   context.CancelFunc
	cancel context.CancelFunc
}

func newScanSyncState(dir string) *scanSyncState {
	s := &scanSyncState{scanSyncProfiles: &scanSyncProfiles{dir: dir, status: make(map[string]ScanSyncShareView)}, wake: make(chan struct{}, 1)}
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s
	}
	if err == nil {
		err = json.Unmarshal(b, &s.profiles)
	}
	if err != nil {
		s.loadErr = fmt.Errorf("读取扫描同步设置失败：%w", err)
	}
	return s
}

func (p scanSyncProfile) stateID() string {
	key := fmt.Sprintf("%d\x00%s\x00%s\x00%s", p.Scope.Account, p.Scope.Server, p.ShareID, strings.ToLower(p.Config.LocalDir))
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

func (a *App) scanSyncScope() scanSyncScope {
	return scanSyncScope{Account: a.accountID(), Server: a.cli.ServerKey()}
}

func (s scanSyncScope) active() bool { return s.Account > 0 && s.Server != "" }

func (s *scanSyncState) profileIndex(scope scanSyncScope, shareID string) int {
	for i, p := range s.profiles {
		if p.Scope == scope && p.ShareID == shareID {
			return i
		}
	}
	return -1
}

func (s *scanSyncState) saveProfile(i int, p scanSyncProfile) error {
	updated := append([]scanSyncProfile(nil), s.profiles...)
	if i == -1 {
		updated = append(updated, p)
	} else {
		updated[i] = p
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(s.dir, "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.dir, "settings.json")); err != nil {
		return err
	}
	if i >= 0 {
		delete(s.status, s.profiles[i].stateID())
	}
	s.profiles = updated
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}

// ScanSyncSettings 返回当前账号和储存端的扫描共享同步设置，可离线查看。
func (a *App) ScanSyncSettings() ([]ScanSyncShareView, error) {
	out := []ScanSyncShareView{}
	scope, s := a.scanSyncScope(), a.scanSync
	if !scope.active() || s == nil {
		return out, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return nil, s.loadErr
	}
	for _, p := range s.profiles {
		if p.Scope != scope {
			continue
		}
		v := s.status[p.stateID()]
		v.ShareID, v.Name = p.ShareID, p.Name
		v.LocalRoot, v.KeepDeleted = p.Config.LocalDir, p.Config.KeepDeleted
		v.Folders = cloneScanSyncRules(p.Config.Rules)
		v.Files = cloneScanSyncRules(p.Config.FileRules)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func cloneScanSyncRules(rules map[string]bool) map[string]bool {
	cloned := make(map[string]bool, len(rules))
	for path, enabled := range rules {
		cloned[path] = enabled
	}
	return cloned
}

func (a *App) PickScanSyncDirectory() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("窗口未就绪")
	}
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: "选择扫描共享同步位置"})
}

// OpenScanSyncFolder opens the selected scan folder's local copy in Explorer.
func (a *App) OpenScanSyncFolder(shareID, folder string) error {
	scope := a.scanSyncScope()
	cfg, err := a.scanSyncConfig(scope, shareID)
	if err != nil {
		return err
	}
	if cfg.LocalDir == "" {
		return fmt.Errorf("请先设置此扫描共享的本机同步位置")
	}
	path, err := cfg.LocalFolder(folder)
	if err != nil {
		return err
	}
	if scope != a.scanSyncScope() {
		return fmt.Errorf("账号或储存端已切换，请重新选择共享")
	}
	return a.OpenFolder(path)
}

// OpenScanSyncFile uses the local copy if present. A false result leaves online viewing available.
func (a *App) OpenScanSyncFile(shareID, path string) (bool, error) {
	localPath, err := a.scanSyncLocalFile(shareID, path)
	if err != nil || localPath == "" {
		return false, err
	}
	if err := a.OpenFile(localPath); err != nil {
		return false, err
	}
	return true, nil
}

// RevealScanSyncFile opens Explorer and selects the local scan file.
func (a *App) RevealScanSyncFile(shareID, path string) error {
	localPath, err := a.scanSyncLocalFile(shareID, path)
	if err != nil {
		return err
	}
	if localPath == "" {
		return fmt.Errorf("找不到可打开的本机文件，请刷新同步状态")
	}
	return a.RevealFile(localPath)
}

func (a *App) scanSyncLocalFile(shareID, path string) (string, error) {
	scope := a.scanSyncScope()
	if !scope.active() || a.scanSync == nil {
		return "", nil
	}
	cfg, err := a.scanSyncConfig(scope, shareID)
	if err != nil {
		return "", err
	}
	localPath := cfg.LocalFilePath(path)
	if scope != a.scanSyncScope() {
		return "", fmt.Errorf("账号或储存端已切换，请重新选择共享")
	}
	return localPath, nil
}

// ScanSyncFileStatus checks a batch of scan paths at the share's local destination.
func (a *App) ScanSyncFileStatus(shareID string, paths []string) (map[string]string, error) {
	if len(paths) > 256 {
		return nil, fmt.Errorf("每次最多查询 256 个文件")
	}
	scope := a.scanSyncScope()
	cfg, err := a.scanSyncConfig(scope, shareID)
	if err != nil {
		return nil, err
	}
	status := cfg.LocalFileStatus(paths)
	if scope != a.scanSyncScope() {
		return nil, fmt.Errorf("账号或储存端已切换，请重新选择共享")
	}
	return status, nil
}

func (a *App) scanSyncConfig(scope scanSyncScope, shareID string) (scansync.Config, error) {
	state := a.scanSync
	if !scope.active() || state == nil {
		return scansync.Config{}, fmt.Errorf("请先登录并选择储存端")
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.loadErr != nil {
		return scansync.Config{}, state.loadErr
	}
	if i := state.profileIndex(scope, shareID); i >= 0 {
		return state.profiles[i].Config, nil
	}
	return scansync.Config{}, nil
}

func scanSyncShare(shares []proto.Share, shareID string) (proto.Share, error) {
	for _, share := range shares {
		if share.ID == shareID && share.Kind == "scan" && share.CanDownload {
			return share, nil
		}
	}
	return proto.Share{}, fmt.Errorf("该共享当前不可用于同步，请确认扫描共享和下载权限")
}

func (a *App) requireScanSyncShare(scope scanSyncScope, shareID string) (proto.Share, error) {
	ctx, cancel := context.WithTimeout(a.workerContext(), 15*time.Second)
	defer cancel()
	var shares []proto.Share
	var err error
	if a.scanCloudRoute() {
		shares, err = a.scanCloudShares(ctx)
	} else if a.isConnOK() && (a.tabManager == nil || a.isTabAccountProven()) {
		shares, err = a.cli.SharesCtx(ctx)
	} else {
		return proto.Share{}, fmt.Errorf("请先连接储存端或云端")
	}
	if err != nil {
		return proto.Share{}, err
	}
	if scope != a.scanSyncScope() {
		return proto.Share{}, fmt.Errorf("账号或储存端已切换，请重新选择共享")
	}
	return scanSyncShare(shares, shareID)
}

func scanSyncDirsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(a); err == nil {
		a = resolved
	}
	if resolved, err := filepath.EvalSymlinks(b); err == nil {
		b = resolved
	}
	a, b = strings.ToLower(filepath.Clean(a)), strings.ToLower(filepath.Clean(b))
	sep := string(filepath.Separator)
	return a == b || strings.HasPrefix(a, strings.TrimSuffix(b, sep)+sep) ||
		strings.HasPrefix(b, strings.TrimSuffix(a, sep)+sep)
}

// SetScanSyncTarget 设置每个扫描共享的本机位置和删除规则。
func (a *App) SetScanSyncTarget(shareID, localRoot string, keepDeleted bool) error {
	scope, s := a.scanSyncScope(), a.scanSync
	if !scope.active() || s == nil {
		return fmt.Errorf("请先登录并连接储存端")
	}
	localRoot, err := scansync.ValidateLocalDir(localRoot)
	if err != nil {
		return err
	}
	s.mu.Lock()
	exists := s.profileIndex(scope, shareID) >= 0
	s.mu.Unlock()
	var name string
	if !exists {
		share, err := a.requireScanSyncShare(scope, shareID)
		if err != nil {
			return err
		}
		name = share.Name
	}
	s.mu.Lock()
	err = a.setScanSyncTargetLocked(s, scope, shareID, name, localRoot, keepDeleted)
	s.mu.Unlock()
	if err == nil {
		a.wakeScanSync()
	}
	return err
}

func (a *App) setScanSyncTargetLocked(s *scanSyncState, scope scanSyncScope, shareID, name, localRoot string, keepDeleted bool) error {
	if s.loadErr != nil {
		return s.loadErr
	}
	if scope != a.scanSyncScope() {
		return fmt.Errorf("账号或储存端已切换，请重新选择共享")
	}
	if scanSyncDirsOverlap(localRoot, a.cli.Config().DriveFolder) || scanSyncDirsOverlap(localRoot, filepath.Dir(s.dir)) {
		return fmt.Errorf("请选择独立于个人网盘和 XT 配置目录的本机文件夹")
	}
	i := s.profileIndex(scope, shareID)
	for j, other := range s.profiles {
		if i != j && scanSyncDirsOverlap(localRoot, other.Config.LocalDir) {
			return fmt.Errorf("此位置与扫描共享「%s」的同步目录重叠，请选择另一个目录", other.Name)
		}
	}
	p := scanSyncProfile{Scope: scope, ShareID: shareID, Name: name}
	if i >= 0 {
		p = s.profiles[i]
	}
	p.Config.LocalDir, p.Config.KeepDeleted = localRoot, keepDeleted
	return s.saveProfile(i, p)
}

// SetScanFolderSync 改变某个文件夹及下级的同步状态，空路径表示整个共享。
func (a *App) SetScanFolderSync(shareID, folder string, enabled bool) error {
	return a.setScanSyncRule(shareID, folder, enabled, false)
}

// SetScanFileSync changes just one scan file, overriding inherited folder rules.
func (a *App) SetScanFileSync(shareID, path string, enabled bool) error {
	return a.setScanSyncRule(shareID, path, enabled, true)
}

func (a *App) setScanSyncRule(shareID, path string, enabled, singleFile bool) error {
	scope, s := a.scanSyncScope(), a.scanSync
	if !scope.active() || s == nil {
		return fmt.Errorf("请先登录并连接储存端")
	}
	path, err := scansync.FolderPath(path)
	if err != nil {
		return err
	}
	if singleFile && path == "" {
		return fmt.Errorf("请选择要同步的文件")
	}
	if enabled {
		if _, err := a.requireScanSyncShare(scope, shareID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	err = a.setScanSyncRuleLocked(s, scope, shareID, path, enabled, singleFile)
	s.mu.Unlock()
	if err == nil {
		a.wakeScanSync()
	}
	return err
}

func (a *App) setScanSyncRuleLocked(s *scanSyncState, scope scanSyncScope, shareID, path string, enabled, singleFile bool) error {
	if s.loadErr != nil {
		return s.loadErr
	}
	if scope != a.scanSyncScope() {
		return fmt.Errorf("账号或储存端已切换，请重新选择共享")
	}
	i := s.profileIndex(scope, shareID)
	if i < 0 || s.profiles[i].Config.LocalDir == "" {
		return fmt.Errorf("请先设置此扫描共享的本机同步位置")
	}
	p := s.profiles[i]
	if singleFile {
		p.Config.FileRules = updateScanSyncRules(p.Config.FileRules, path, enabled, false)
	} else {
		p.Config.Rules = updateScanSyncRules(p.Config.Rules, path, enabled, !enabled)
	}
	return s.saveProfile(i, p)
}

func updateScanSyncRules(rules map[string]bool, path string, enabled, clearChildren bool) map[string]bool {
	next := cloneScanSyncRules(rules)
	folded := strings.ToLower(path)
	for previous := range next {
		key := strings.ToLower(previous)
		if key == folded || (clearChildren && (path == "" || strings.HasPrefix(key, folded+"/"))) {
			delete(next, previous)
		}
	}
	next[path] = enabled
	return next
}

func (a *App) RunScanSync() error {
	if a.scanSync == nil || !a.scanSyncScope().active() || (!a.isConnOK() && !a.scanCloudRoute()) {
		return fmt.Errorf("请先连接储存端")
	}
	a.wakeScanSync()
	return nil
}

func (a *App) wakeScanSync() {
	if s := a.scanSync; s != nil {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (a *App) cancelScanSync() {
	if s := a.scanSync; s != nil {
		s.mu.Lock()
		if s.cancel != nil {
			s.cancel()
		}
		s.mu.Unlock()
	}
}

func (a *App) startScanSync() {
	s := a.scanSync
	if s == nil {
		return
	}
	ctx, stop := context.WithCancel(a.workerContext())
	s.stop = stop
	go func() {
		timer := time.NewTimer(scanSyncInterval)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			case <-s.wake:
			}
			timer.Stop()
			a.scanSyncOnce(ctx)
			timer.Reset(scanSyncInterval)
		}
	}()
}

func (a *App) scanSyncOnce(parent context.Context) {
	s := a.scanSync
	scope := a.scanSyncScope()
	if parent.Err() != nil || !scope.active() || (!a.isConnOK() && !a.scanCloudRoute()) {
		return
	}
	s.mu.Lock()
	var pending []scanSyncProfile
	if s.loadErr == nil {
		for _, p := range s.profiles {
			if p.Scope == scope && p.Config.ShouldVisit("") {
				pending = append(pending, p)
			}
		}
	}
	if len(pending) == 0 {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	var shares []proto.Share
	var connectErr error
	var direct *pmclient.Client
	var cloud *pmcloud.Client
	if a.scanCloudRoute() {
		cloud = a.cloudClient()
		shares, connectErr = scanShares(ctx, cloud)
	} else if a.tabManager == nil || a.isTabAccountProven() {
		direct, shares, connectErr = a.scanSyncClient(ctx, scope)
		if direct != nil {
			defer direct.Close()
		}
	} else {
		return
	}
	for _, p := range pending {
		if ctx.Err() != nil || scope != a.scanSyncScope() {
			return
		}
		if connectErr != nil {
			a.setScanSyncStatus(ctx, p, ScanSyncShareView{Error: connectErr.Error()})
			continue
		}
		if _, err := scanSyncShare(shares, p.ShareID); err != nil {
			a.setScanSyncStatus(ctx, p, ScanSyncShareView{Error: err.Error()})
			continue
		}
		a.setScanSyncStatus(ctx, p, ScanSyncShareView{Running: true})
		manifest := filepath.Join(s.dir, "manifests", p.stateID()+".sqlite")
		var source scansync.Source = scanSyncRemote{client: direct, shareID: p.ShareID}
		if cloud != nil {
			source = cloudScanSource{client: cloud, share: p.ShareID}
		}
		result, err := scansync.Run(ctx, source, p.Config, manifest)
		v := ScanSyncShareView{Downloaded: result.Downloaded, Removed: result.Removed, Conflicts: result.Conflicts}
		if err != nil {
			v.Error = err.Error()
		} else {
			v.LastSync = time.Now().Format(time.RFC3339)
			if cloud != nil && !p.Config.KeepDeleted {
				v.Notice = "使用云端快照同步，本机多出的文件会保留至直连核对。"
			} else if !result.AllowDeletes && !p.Config.KeepDeleted {
				v.Notice = "当前储存端版本仅支持同步下载和更新。升级储存端后可同步删除。"
			}
		}
		a.setScanSyncStatus(ctx, p, v)
	}
}

func (a *App) scanSyncClient(ctx context.Context, scope scanSyncScope) (*pmclient.Client, []proto.Share, error) {
	setup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := a.cli.PinnedStorage(setup, scope.Server)
	if client == nil || scope != a.scanSyncScope() {
		return client, nil, fmt.Errorf("账号或储存端已切换")
	}
	hello, err := client.HelloCtx(setup)
	if err != nil {
		return client, nil, err
	}
	if hello.APIVersion != proto.APIVersion || hello.InstallID != client.Config().InstallID {
		return client, nil, fmt.Errorf("储存端的身份或协议版本发生变更，请重新连接后同步")
	}
	shares, err := client.SharesCtx(setup)
	return client, shares, err
}

func (a *App) setScanSyncStatus(ctx context.Context, p scanSyncProfile, v ScanSyncShareView) {
	s, key := a.scanSync, p.stateID()
	s.mu.Lock()
	if ctx.Err() != nil {
		if old := s.status[key]; old.Running {
			old.Running = false
			s.status[key] = old
		}
	} else {
		if v.LastSync == "" {
			v.LastSync = s.status[key].LastSync
		}
		s.status[key] = v
	}
	s.mu.Unlock()
	a.emit("scan-sync:changed", nil)
}
