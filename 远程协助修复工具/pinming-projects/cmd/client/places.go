package main

import (
	"context"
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
	return a.AccountStatus().LoggedIn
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
	if cfg.EnsurePlacesMigrated(shareIDs(shares)) {
		_ = pmclient.SaveConfig(cfg)
	}
}

func (a *App) listSharesSoft() []proto.Share {
	shares, err := a.cli.Shares()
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
	cfg := a.cli.Config()
	cfg.SetPlaceOn(shareID, on)
	if err := pmclient.SaveConfig(cfg); err != nil {
		return PlaceStatus{}, err
	}
	return a.SyncPlaces()
}

// ClearPlaces 未登录或不允许时删掉此电脑上的 XT 入口。
func (a *App) ClearPlaces() {
	a.stopPlaceServer()
	_ = winplace.RemoveOurs()
}

// SyncPlaces 连接成功后把已勾选的共享加到此电脑。未登录只清入口。
func (a *App) SyncPlaces() (PlaceStatus, error) {
	if !a.accountOK() {
		a.ClearPlaces()
		return a.placeStatus(nil, false, placeNeedLoginMsg(false), ""), nil
	}
	shares, err := a.cli.Shares()
	if err != nil {
		a.ParkPlaces()
		return a.placeStatus(nil, false, "", err.Error()), err
	}
	a.migratePlaces(shares)

	places := make([]winplace.Place, 0, len(shares))
	for _, s := range shares {
		if !a.cli.Config().PlaceOn(s.ID) {
			continue
		}
		places = append(places, winplace.Place{ID: s.ID, Name: s.Name})
	}
	if len(places) == 0 {
		a.stopPlaceServer()
		if err := winplace.Sync(nil, 0, exePath()); err != nil {
			return a.placeStatus(shares, false, placeEmptyMsg(), "写网络位置失败："+err.Error()), err
		}
		return a.placeStatus(shares, false, placeEmptyMsg(), a.placeWarning()), nil
	}
	if err := a.ensurePlaceServer(); err != nil {
		a.ParkPlaces()
		return a.placeStatus(shares, false, "", "无法在本机开放文件夹入口："+err.Error()), err
	}
	a.placeMu.Lock()
	port := 0
	if a.placeSrv != nil {
		port = a.placeSrv.Port()
	}
	a.placeMu.Unlock()

	if err := probePlacePort(port); err != nil {
		a.ParkPlaces()
		return a.placeStatus(shares, false, "", "本机文件夹入口未就绪："+err.Error()+"，已改回占位目录"), err
	}

	if err := winplace.Sync(places, port, exePath()); err != nil {
		st := a.placeStatus(shares, true, "", "写网络位置失败："+err.Error())
		return st, err
	}
	warn := a.collectPlaceWarn()
	msg := fmt.Sprintf("已添加到此电脑的网络位置（%d 个）", len(places))
	return a.placeStatus(shares, true, msg, warn), nil
}

// ParkPlaces 入口留在此电脑，改指向「请先打开用户端」。
func (a *App) ParkPlaces() {
	a.stopPlaceServer()
	_ = winplace.ParkAll(exePath())
}

// OpenThisPC 打开此电脑，方便用户看到网络位置。
func (a *App) OpenThisPC() error {
	return winplace.OpenThisPC()
}

func (a *App) ensurePlaceServer() error {
	a.placeMu.Lock()
	defer a.placeMu.Unlock()
	if a.placeSrv != nil {
		return nil
	}
	srv, err := placefs.Start(placeAPI{c: a.cli})
	if err != nil {
		return err
	}
	a.placeSrv = srv
	return nil
}

func (a *App) stopPlaceServer() {
	a.placeMu.Lock()
	srv := a.placeSrv
	a.placeSrv = nil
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

func probePlacePort(port int) error {
	if port <= 0 {
		return fmt.Errorf("端口无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", fmt.Sprintf("http://127.0.0.1:%d/", port), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("本机入口无响应")
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("本机入口返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

func placeListCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), placeListTimeout)
}

// placeAPI 把 pmclient 接到 placefs.Backend。
type placeAPI struct{ c *pmclient.Client }

func (b placeAPI) Shares() ([]proto.Share, error) {
	ctx, cancel := placeListCtx()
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

func (b placeAPI) ScanList(shareID, rel string) ([]proto.ScanEntry, error) {
	ctx, cancel := placeListCtx()
	defer cancel()
	return b.c.ScanListCtx(ctx, shareID, rel)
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
