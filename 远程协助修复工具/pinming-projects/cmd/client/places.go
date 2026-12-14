package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pinming-projects/internal/placefs"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/winplace"
)

// 网络位置列目录必须快失败：资源管理器卡在 PROPFIND 上就是未响应。
const placeListTimeout = 8 * time.Second

// PlaceShare 某个共享在此电脑上的挂载状态。
type PlaceShare struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Mounted bool   `json:"mounted"`
}

// PlaceStatus 网络位置当前状态，给界面提示用。
type PlaceStatus struct {
	Enabled  bool         `json:"enabled"`
	LoggedIn bool         `json:"loggedIn"`
	Live     bool         `json:"live"`
	Count    int          `json:"count"`
	Shares   []PlaceShare `json:"shares"`
	Message  string       `json:"message"`
	Warning  string       `json:"warning"`
}

func exePath() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

func (a *App) accountOK() bool {
	if a.tabManager != nil {
		return a.accountID() > 0
	}
	return a.AccountStatus().LoggedIn
}

func (a *App) networkPlaceScope() string {
	if a.tabManager == nil {
		return ""
	}
	return storagePlaceScope(a.tabAccount, a.cli.ServerKey())
}

func (a *App) legacyPlaceOwner() bool {
	if a.tabManager == nil {
		return false
	}
	key := a.cli.ServerKey()
	a.tabManager.mu.Lock()
	defer a.tabManager.mu.Unlock()
	return key == a.tabManager.legacyKey
}

func (a *App) placeStorageName() string {
	key := a.cli.ServerKey()
	name := a.cli.ServerName(key)
	if name == key {
		return a.cli.Config().Host
	}
	return name
}

func shareIDs(shares []proto.Share) []string {
	ids := make([]string, 0, len(shares))
	for _, s := range shares {
		if s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func (a *App) migratePlaces(shares []proto.Share) {
	cfg := a.cli.Config()
	if !cfg.PlacesMigrated {
		_ = a.cli.UpdateConfig(func(c *pmclient.Config) { c.EnsurePlacesMigrated(shareIDs(shares)) })
	}
}

func (a *App) listSharesSoft() []proto.Share {
	shares, err := a.placeBackend().Shares(a.workerContext())
	if err != nil {
		return nil
	}
	return shares
}

func (a *App) placeStatus(shares []proto.Share, live bool, msg, warn string) PlaceStatus {
	ok := a.accountOK()
	items := make([]PlaceShare, 0, len(shares))
	n := 0
	for _, s := range shares {
		on := ok && a.cli.Config().PlaceOn(s.ID)
		items = append(items, PlaceShare{ID: s.ID, Name: s.Name, Mounted: on})
		if on {
			n++
		}
	}
	if msg == "" {
		msg = placeNeedLoginMsg(ok)
	}
	return PlaceStatus{
		Enabled:  n > 0,
		LoggedIn: ok,
		Live:     live,
		Count:    n,
		Shares:   items,
		Message:  msg,
		Warning:  warn,
	}
}

func placeNeedLoginMsg(ok bool) string {
	if ok {
		return ""
	}
	return "请先登录后再添加网络位置"
}

func placeEmptyMsg() string {
	return "还没有勾选要显示的共享。在左侧共享旁点「此电脑」，或在设置里按共享勾选。"
}

// PlaceSettings 每个共享是否挂到此电脑。未登录不能开网络位置。
func (a *App) PlaceSettings() PlaceStatus {
	ok := a.accountOK()
	shares := a.listSharesSoft()
	if ok {
		a.migratePlaces(shares)
	}
	return a.placeStatus(shares, false, placeNeedLoginMsg(ok), a.placeWarning())
}

// SetShareNetworkPlace 开或关某一个共享的网络位置。须已登录。
func (a *App) SetShareNetworkPlace(shareID string, on bool) (PlaceStatus, error) {
	if !a.accountOK() {
		a.ClearPlaces()
		return a.placeStatus(a.listSharesSoft(), false, placeNeedLoginMsg(false), ""),
			fmt.Errorf("%s", placeNeedLoginMsg(false))
	}
	shareID = strings.TrimSpace(shareID)
	if shareID == "" {
		return PlaceStatus{LoggedIn: true}, fmt.Errorf("没有指定共享")
	}
	if err := a.cli.UpdateConfig(func(c *pmclient.Config) { c.SetPlaceOn(shareID, on) }); err != nil {
		return PlaceStatus{}, err
	}
	return a.SyncPlaces()
}

// ClearPlaces removes the entries managed by this tab, or all when logging out of the app.
func (a *App) ClearPlaces() {
	a.placeOps.Lock()
	defer a.placeOps.Unlock()
	a.clearPlacesLocked()
}

func (a *App) clearPlacesLocked() {
	if a.tabManager == nil {
		_ = winplace.RemoveOurs()
	} else if scope := a.networkPlaceScope(); scope != "" {
		_ = winplace.RemoveScoped(scope)
	}
	a.stopPlaceServer()
}

// SyncPlaces 连接成功后把已勾选的共享加到此电脑。未登录只清入口。
func (a *App) SyncPlaces() (PlaceStatus, error) {
	a.placeOps.Lock()
	defer a.placeOps.Unlock()
	ctx := a.workerContext()
	if a.tabManager != nil {
		if ready := a.tabManager.app.placeBootstrap; ready != nil {
			select {
			case <-ready:
			case <-ctx.Done():
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return PlaceStatus{}, err
	}
	if !a.accountOK() {
		a.clearPlacesLocked()
		return a.placeStatus(nil, false, placeNeedLoginMsg(false), ""), nil
	}
	backend := a.placeBackend()
	shares, err := backend.Shares(ctx)
	if err != nil {
		// A transient website or network error must not tear down Explorer's
		// active reads or remove its range leases. Every new cloud read still
		// checks the current account and asks the website for authorization.
		a.placeMu.Lock()
		sameMount := a.placeSrv != nil && a.placeScope == a.networkPlaceScope()
		a.placeMu.Unlock()
		keep := sameMount && a.accountOK() && ctx.Err() == nil && !errors.Is(err, os.ErrPermission) && !scanCloudAccessDenied(err) && (backend.cloudOnly() || pmclient.IsUnreachable(err))
		if !keep {
			a.parkPlacesLocked()
		}
		return a.placeStatus(nil, keep, "", err.Error()), err
	}
	a.migratePlaces(shares)
	scope := a.networkPlaceScope()

	places := make([]winplace.Place, 0, len(shares))
	for _, s := range shares {
		if !a.cli.Config().PlaceOn(s.ID) {
			continue
		}
		places = append(places, winplace.Place{ID: s.ID, Name: s.Name})
	}
	if len(places) == 0 {
		if err := a.writeNetworkPlaces(scope, nil, 0); err != nil {
			return a.placeStatus(shares, false, placeEmptyMsg(), "写网络位置失败："+err.Error()), err
		}
		a.stopPlaceServer()
		return a.placeStatus(shares, false, placeEmptyMsg(), a.placeWarning()), nil
	}
	if err := a.ensurePlaceServer(scope); err != nil {
		a.parkPlacesLocked()
		return a.placeStatus(shares, false, "", "无法在本机开放文件夹入口："+err.Error()), err
	}
	a.placeMu.Lock()
	port := 0
	if a.placeSrv != nil {
		port = a.placeSrv.Port()
	}
	a.placeMu.Unlock()

	if err := probePlacePort(port, scope); err != nil {
		a.parkPlacesLocked()
		return a.placeStatus(shares, false, "", "本机文件夹入口未就绪："+err.Error()+"，已改回占位目录"), err
	}

	if err := a.workerContext().Err(); err != nil {
		a.parkPlacesLocked()
		return PlaceStatus{}, err
	}
	if err := a.writeNetworkPlaces(scope, places, port); err != nil {
		st := a.placeStatus(shares, true, "", "写网络位置失败："+err.Error())
		return st, err
	}
	warn := a.collectPlaceWarn()
	msg := fmt.Sprintf("已添加到此电脑的网络位置（%d 个）", len(places))
	return a.placeStatus(shares, true, msg, warn), nil
}

func (a *App) writeNetworkPlaces(scope string, places []winplace.Place, port int) error {
	if a.tabManager == nil {
		return winplace.Sync(places, port, exePath())
	}
	if scope == "" {
		return fmt.Errorf("无法识别这台储存端的网络位置")
	}
	if err := winplace.SyncScoped(scope, a.placeStorageName(), places, port, exePath()); err != nil {
		return err
	}
	if a.legacyPlaceOwner() {
		return winplace.RemoveLegacy()
	}
	return nil
}

// ParkPlaces leaves this storage's shortcuts in This PC with an offline destination.
func (a *App) ParkPlaces() {
	a.placeOps.Lock()
	defer a.placeOps.Unlock()
	a.parkPlacesLocked()
}

func (a *App) parkPlacesLocked() {
	if a.tabManager == nil {
		_ = winplace.ParkAll(exePath())
	} else if scope := a.networkPlaceScope(); scope != "" {
		_ = winplace.ParkScoped(scope, exePath())
	}
	a.stopPlaceServer()
}

// OpenThisPC 打开此电脑，方便用户看到网络位置。
func (a *App) OpenThisPC() error {
	return winplace.OpenThisPC()
}

func (a *App) ensurePlaceServer(scope string) error {
	a.placeMu.Lock()
	previous, oldScope := a.placeSrv, a.placeScope
	a.placeMu.Unlock()
	if previous != nil {
		if oldScope == scope {
			return nil
		}
		_ = winplace.ParkScoped(oldScope, exePath())
		a.stopPlaceServer()
	}
	prefix := ""
	if scope != "" {
		prefix = "/" + winplace.ScopePath(scope)
	}
	srv, err := placefs.StartScoped(a.placeBackend(), prefix)
	if err != nil {
		return err
	}
	a.placeMu.Lock()
	a.placeSrv, a.placeScope = srv, scope
	a.placeMu.Unlock()
	return nil
}

func (a *App) stopPlaceServer() {
	a.placeMu.Lock()
	srv := a.placeSrv
	a.placeSrv, a.placeScope = nil, ""
	a.placeMu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

func (a *App) collectPlaceWarn() string {
	var parts []string
	if err := winplace.RaiseSizeLimit(); err != nil {
		parts = append(parts, "大文件（超过约 50MB）在资源管理器里可能失败，请改用用户端上传下载")
	}
	if err := winplace.EnsureWebClient(); err != nil {
		parts = append(parts, "未能启动 WebClient 服务，网络位置可能打不开")
	}
	msg := joinWarn(parts)
	a.placeMu.Lock()
	a.placeWarn = msg
	a.placeMu.Unlock()
	return msg
}

func (a *App) placeWarning() string {
	a.placeMu.Lock()
	defer a.placeMu.Unlock()
	return a.placeWarn
}

func joinWarn(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for i := 1; i < len(parts); i++ {
		out += "；" + parts[i]
	}
	return out
}

func (a *App) shutdown(_ context.Context) {
	if a.tabs != nil {
		a.tabs.shutdown()
	}
	if a.scanSync != nil && a.scanSync.stop != nil {
		a.scanSync.stop()
	}
	clearPreviewCache()
	a.UnlockDriveAll()
	if a.drive != nil {
		a.drive.Stop()
	}
	a.ParkPlaces()
	if a.win != nil {
		a.win.Stop()
	}
}

func probePlacePort(port int, scope string) error {
	if port <= 0 {
		return fmt.Errorf("端口无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	root := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if scope != "" {
		root += winplace.ScopePath(scope) + "/"
	}
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", root, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("本机入口无响应")
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("本机入口返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

func placeListCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), placeListTimeout)
}

// placeAPI 把 pmclient 接到 placefs.Backend。
type placeAPI struct{ c *pmclient.Client }

func (b placeAPI) Shares(ctx context.Context) ([]proto.Share, error) {
	ctx, cancel := context.WithTimeout(ctx, placeListTimeout)
	defer cancel()
	return b.c.SharesCtx(ctx)
}

func (b placeAPI) Projects(shareID string) ([]proto.Project, error) {
	ctx, cancel := placeListCtx()
	defer cancel()
	return b.c.ProjectsCtx(ctx, shareID)
}

func (b placeAPI) Files(projectID, category, relDir string) ([]proto.FileItem, error) {
	ctx, cancel := placeListCtx()
	defer cancel()
	return b.c.FilesCtx(ctx, projectID, category, relDir)
}

func (b placeAPI) MkdirCategory(projectID, category, relDir, name string) error {
	return b.c.MkdirCategory(projectID, category, relDir, name)
}

func (b placeAPI) OpenDownload(ctx context.Context, fileID string) (io.ReadCloser, int64, error) {
	return b.c.OpenDownload(ctx, fileID)
}

func (b placeAPI) OpenDownloadAt(ctx context.Context, fileID string, offset int64) (io.ReadCloser, int64, error) {
	return b.c.OpenDownloadAt(ctx, fileID, offset)
}

func (b placeAPI) ScanList(ctx context.Context, shareID, rel string) ([]proto.ScanEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, placeListTimeout)
	defer cancel()
	return b.c.ScanListMetadataCtx(ctx, shareID, rel)
}

func (b placeAPI) ScanMkdir(shareID, rel, name string) error {
	return b.c.ScanMkdir(shareID, rel, name)
}

func (b placeAPI) ScanRename(shareID, rel, oldName, newName string) error {
	return b.c.ScanRename(shareID, rel, oldName, newName)
}

func (b placeAPI) ScanDelete(id string) error { return b.c.ScanDelete(id) }

func (b placeAPI) UploadPath(ctx context.Context, localPath string, dest placefs.UploadDest) error {
	return b.c.UploadFile(ctx, localPath, pmclient.UploadTarget{
		ShareID: dest.ShareID, ProjectID: dest.ProjectID,
		Category: dest.Category, ScanPath: dest.ScanPath, RelDir: dest.RelDir, Overwrite: true,
	}, "place-"+filepath.Base(localPath), nil)
}

func (b placeAPI) DeleteFile(fileID string) error { return b.c.DeleteFile(fileID) }

func (b placeAPI) RenameFile(fileID, name string) error { return b.c.RenameFile(fileID, name) }
