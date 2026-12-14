package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/account"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/pmcloud"
)

// 项目云端（测试版）：储存端连不上时，上传先传到云端，储存端恢复后自动收回；
// 储存端离线时还能在「云端」页里浏览、上传、下载（云端保留的项目和离线期间的新文件）。

const (
	cloudDownAfter   = 15 * time.Second // 连续探测失败这么久才算储存端下线，免得网络抖一下就切
	cloudStatusFresh = 2 * time.Minute
	cloudWatchEvery  = time.Minute
	cloudSentKeep    = 30 * 24 * time.Hour
)

type cloudState struct {
	mu        sync.Mutex
	downSince time.Time
	status    *pmcloud.Status
	statusKey [sha256.Size]byte
	statusAt  time.Time
	statusErr error
	statusSeq uint64
	fetching  [sha256.Size]byte
	watchOnce sync.Once
	speed     int64 // 最近一次测得的云端上传速度（字节/秒）
	speedAt   time.Time
}

var errCloudIdentityMissing = errors.New("请先登录本站账号并连接储存端后使用云端")

// CloudSpeed 云端上传测速的结果给界面。
type CloudSpeed struct {
	BytesPerSec int64  `json:"bytesPerSec"`
	At          string `json:"at"`
}

// CloudSpeedTest 测这台电脑传到云端有多快，用来估算「改传云端」要多久。10 分钟内用上次的结果。
func (a *App) CloudSpeedTest() (*CloudSpeed, error) {
	a.cloud.mu.Lock()
	if a.cloud.speed > 0 && time.Since(a.cloud.speedAt) < 10*time.Minute {
		out := &CloudSpeed{BytesPerSec: a.cloud.speed, At: a.cloud.speedAt.Format("15:04")}
		a.cloud.mu.Unlock()
		return out, nil
	}
	a.cloud.mu.Unlock()
	cc := a.cloudClient()
	if cc == nil {
		return nil, errors.New("登录本站账号后才能用云端")
	}
	ctx, cancel := context.WithTimeout(a.workerContext(), 70*time.Second)
	defer cancel()
	sp, err := cc.SpeedTest(ctx)
	if err != nil {
		return nil, err
	}
	a.cloud.mu.Lock()
	a.cloud.speed, a.cloud.speedAt = sp, time.Now()
	a.cloud.mu.Unlock()
	return &CloudSpeed{BytesPerSec: sp, At: time.Now().Format("15:04")}, nil
}

// noteStorageReach GetState 每次探测后调用，记下从什么时候开始连不上。
func (a *App) noteStorageReach(ok bool) {
	a.cloud.mu.Lock()
	defer a.cloud.mu.Unlock()
	if ok {
		a.cloud.downSince = time.Time{}
	} else if a.cloud.downSince.IsZero() {
		a.cloud.downSince = time.Now()
	}
}

// cloudClient 当前储存端 + 本机账号的云端客户端；没登录或还没连过这台储存端时返回 nil。
func (a *App) cloudClient() *pmcloud.Client {
	if a.cli == nil {
		return nil
	}
	cfg := a.cli.Config()
	if cfg == nil || cfg.InstallID == "" || cfg.DeviceID == "" {
		return nil
	}
	f, err := account.Load()
	if err != nil || f == nil || f.Token == "" || !a.acceptsAccount(f.User.ID) {
		return nil
	}
	return &pmcloud.Client{
		API:       pmcloud.API{Base: a.panelBase(), Token: f.Token, HTTP: &http.Client{Timeout: 30 * time.Second}},
		InstallID: cfg.InstallID,
		DeviceID:  cfg.DeviceID,
	}
}

func cloudStatusKey(cc *pmcloud.Client) [sha256.Size]byte {
	return sha256.Sum256([]byte(cc.InstallID + "\x00" + cc.DeviceID + "\x00" + cc.Token))
}

// fetchCloudStatus 问网站一次，结果缓存两分钟。
func (a *App) fetchCloudStatus(ctx context.Context, cc *pmcloud.Client) (*pmcloud.Status, error) {
	a.cloud.mu.Lock()
	a.cloud.statusSeq++
	seq := a.cloud.statusSeq
	a.cloud.mu.Unlock()
	st, err := cc.Status(ctx)
	a.cloud.mu.Lock()
	if seq == a.cloud.statusSeq {
		a.cloud.statusAt = time.Now()
		a.cloud.statusKey = cloudStatusKey(cc)
		a.cloud.status, a.cloud.statusErr = st, err
	}
	a.cloud.mu.Unlock()
	return st, err
}

// cachedCloudStatus 缓存过期就后台刷新，先用旧的。从没查过时同步查一次。
func (a *App) cachedCloudStatus(cc *pmcloud.Client) (*pmcloud.Status, error) {
	if cc == nil {
		return nil, errCloudIdentityMissing
	}
	key := cloudStatusKey(cc)
	a.cloud.mu.Lock()
	st, err, at, sk := a.cloud.status, a.cloud.statusErr, a.cloud.statusAt, a.cloud.statusKey
	busy := a.cloud.fetching == key
	stale := sk != key || time.Since(at) > cloudStatusFresh
	if stale && !busy {
		a.cloud.fetching = key
	}
	a.cloud.mu.Unlock()
	if !stale || busy {
		if sk != key {
			return nil, nil // 当前身份尚无结果
		}
		return st, err
	}
	run := func() (*pmcloud.Status, error) {
		ctx, cancel := context.WithTimeout(a.workerContext(), 10*time.Second)
		defer cancel()
		status, fetchErr := a.fetchCloudStatus(ctx, cc)
		a.cloud.mu.Lock()
		if a.cloud.fetching == key {
			a.cloud.fetching = [sha256.Size]byte{}
		}
		a.cloud.mu.Unlock()
		return status, fetchErr
	}
	if at.IsZero() || sk != key {
		return run()
	}
	go run()
	return st, err
}

// ---------------------------------------------------------------- 队列钩子

type cloudHook struct{ a *App }

func (h cloudHook) Usable() bool {
	st, _ := h.a.cachedCloudStatus(h.a.cloudClient())
	return st != nil && st.Enabled
}

func (h cloudHook) UsableContext(ctx context.Context) bool {
	if ctx.Err() != nil || h.a.workerContext().Err() != nil {
		return false
	}
	cc := h.a.cloudClient()
	if cc == nil {
		return false
	}
	h.a.cloud.mu.Lock()
	status, at, key := h.a.cloud.status, h.a.cloud.statusAt, h.a.cloud.statusKey
	h.a.cloud.mu.Unlock()
	if status != nil && key == cloudStatusKey(cc) && time.Since(at) < cloudStatusFresh {
		return status.Enabled
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status, err := h.a.fetchCloudStatus(ctx, cc)
	return err == nil && status != nil && status.Enabled
}

func (h cloudHook) StorageDown() bool {
	h.a.cloud.mu.Lock()
	defer h.a.cloud.mu.Unlock()
	return !h.a.cloud.downSince.IsZero() && time.Since(h.a.cloud.downSince) >= cloudDownAfter
}

func (h cloudHook) Upload(ctx context.Context, t pmclient.Task, report pmclient.ProgressFunc) error {
	return h.a.cloudUpload(ctx, t, report)
}

func (h cloudHook) Download(ctx context.Context, t pmclient.Task, report pmclient.ProgressFunc) error {
	if t.Kind == "scancloudzip" {
		return h.a.scanCloudZip(ctx, t, report)
	}
	return h.a.cloudDownload(ctx, t, report)
}

func (a *App) cloudUpload(ctx context.Context, t pmclient.Task, report pmclient.ProgressFunc) error {
	name := t.Target.Name
	if name == "" {
		name = filepath.Base(t.LocalPath)
	}
	fail := func(total int64, err error) error {
		if ctx.Err() != nil {
			report(pmclient.Progress{Cloud: true, ID: t.ID, Name: name, Kind: "upload", Total: total, State: "canceled", Message: "已取消（下次可续传）"})
			return ctx.Err()
		}
		report(pmclient.Progress{Cloud: true, ID: t.ID, Name: name, Kind: "upload", Total: total, State: "failed", Message: "云端：" + err.Error()})
		return err
	}
	cc := a.cloudClient()
	if cc == nil {
		return fail(0, errors.New("登录本站账号后才能传到云端"))
	}
	fi, err := os.Stat(t.LocalPath)
	if err != nil {
		return fail(0, fmt.Errorf("打不开文件: %w", err))
	}
	size := fi.Size()
	via, hint := "fallback", "储存端连不上，改传云端：正在比对…"
	if t.CloudPick {
		via, hint = "manual", "传到云端：正在比对…"
	}
	report(pmclient.Progress{Cloud: true, ID: t.ID, Name: name, Kind: "upload", Total: size, State: "running", Message: hint})
	sum, err := pmcloud.FileSHA256(t.LocalPath)
	if err != nil {
		return fail(size, fmt.Errorf("无法计算校验: %w", err))
	}
	req := pmcloud.UploadReq{
		Target: pmcloud.Target{ShareID: t.Target.ShareID, ProjectID: t.Target.ProjectID, Category: t.Target.Category, RelDir: t.Target.RelDir, Name: name},
		OpID:   t.CloudOp, Size: size, SHA256: sum, Via: via,
	}
	start := time.Now()
	base := int64(-1)
	onBytes := func(n int64) {
		if base < 0 {
			base = n
		}
		var speed int64
		if el := time.Since(start).Seconds(); el > 0.5 {
			speed = int64(float64(n-base) / el)
		}
		pct := 100.0
		if size > 0 {
			pct = float64(n) / float64(size) * 100
		}
		report(pmclient.Progress{Cloud: true, ID: t.ID, Name: name, Kind: "upload", Total: size, Done: n, Percent: pct, Speed: speed, State: "running", Message: "正在传到云端"})
	}
	done := false
	for attempt := 0; attempt < 3 && !done; attempt++ {
		plan, err := cc.UploadInit(ctx, req)
		if err != nil {
			return fail(size, err)
		}
		if plan.Done {
			done = true
			break
		}
		err = pmcloud.PutParts(ctx, t.LocalPath, size, *plan, onBytes)
		if errors.Is(err, pmcloud.ErrURLExpired) {
			continue
		}
		if err != nil {
			return fail(size, err)
		}
		report(pmclient.Progress{Cloud: true, ID: t.ID, Name: name, Kind: "upload", Total: size, Done: size, Percent: 100, State: "running", Message: "云端正在合并…"})
		if err := cc.UploadComplete(ctx, plan.FileID); err != nil {
			if pmcloud.IsCode(err, "UPLOAD_INCOMPLETE") {
				continue
			}
			return fail(size, err)
		}
		done = true
	}
	if !done {
		return fail(size, errors.New("多次重试仍未传完，请稍后重试"))
	}
	report(pmclient.Progress{Cloud: true, ID: t.ID, Name: name, Kind: "upload", Total: size, Done: size, Percent: 100, State: "done", Message: "已传到云端，储存端恢复后自动收回"})
	a.rememberCloudSent(cloudSent{Op: t.CloudOp, Name: name, Server: cc.InstallID, At: time.Now().Unix()})
	return nil
}

func (a *App) cloudDownload(ctx context.Context, t pmclient.Task, report pmclient.ProgressFunc) error {
	cc := a.cloudClient()
	fail := func(err error) error {
		if ctx.Err() != nil {
			report(pmclient.Progress{ID: t.ID, Name: t.Name, Kind: "download", Total: t.Size, State: "canceled", Message: "已取消"})
			return ctx.Err()
		}
		report(pmclient.Progress{ID: t.ID, Name: t.Name, Kind: "download", Total: t.Size, State: "failed", Message: "云端：" + err.Error()})
		return err
	}
	if cc == nil {
		return fail(errors.New("登录本站账号后才能从云端下载"))
	}
	if err := os.MkdirAll(t.LocalPath, 0o755); err != nil {
		return fail(err)
	}
	stage := pmclient.DownloadStagePath(t.LocalPath, t.Server, "cloud:"+t.ID)
	if err := os.MkdirAll(filepath.Dir(stage), 0o700); err != nil {
		return fail(err)
	}
	start := time.Now()
	err := pmcloud.Download(ctx, &http.Client{}, func(ctx context.Context) (*http.Request, error) {
		if isScanCloudID(t.FileID) {
			f, err := decodeScanCloud(cc, t.FileID)
			if err != nil {
				return nil, err
			}
			return cc.ScanDownloadRequest(ctx, f.id)
		}
		return cc.DownloadRequest(ctx, t.CloudFile)
	}, stage, t.Size, t.CloudSHA, func(n int64) {
		var speed int64
		if el := time.Since(start).Seconds(); el > 0.5 {
			speed = int64(float64(n) / el)
		}
		pct := 100.0
		if t.Size > 0 {
			pct = float64(n) / float64(t.Size) * 100
		}
		report(pmclient.Progress{ID: t.ID, Name: t.Name, Kind: "download", Total: t.Size, Done: n, Percent: pct, Speed: speed, State: "running", Message: "正在从云端下载"})
	})
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	dest, err := pmclient.CommitDownload(stage, t.LocalPath, t.Name)
	if err != nil {
		return fail(err)
	}
	report(pmclient.Progress{ID: t.ID, Name: filepath.Base(dest), Kind: "download", Total: t.Size, Done: t.Size, Percent: 100, State: "done", LocalPath: dest})
	return nil
}

// ---------------------------------------------------------------- 收回提醒

// cloudSent 本机传到云端、还没被储存端收回的文件，收回后提醒一声。
type cloudSent struct {
	Op     string `json:"op"`
	Name   string `json:"name"`
	Server string `json:"server"`
	At     int64  `json:"at"`
}

var cloudSentMu sync.Mutex

func cloudSentPath() string {
	return filepath.Join(filepath.Dir(pmclient.ConfigPath()), "cloud-sent.json")
}

func loadCloudSent() []cloudSent {
	var out []cloudSent
	if b, err := os.ReadFile(cloudSentPath()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func saveCloudSent(items []cloudSent) {
	b, _ := json.Marshal(items)
	tmp := cloudSentPath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, cloudSentPath())
	}
}

func (a *App) rememberCloudSent(it cloudSent) {
	cloudSentMu.Lock()
	items := loadCloudSent()
	for _, x := range items {
		if x.Op == it.Op {
			cloudSentMu.Unlock()
			return
		}
	}
	saveCloudSent(append(items, it))
	cloudSentMu.Unlock()
	a.startCloudWatch()
}

func (a *App) startCloudWatch() {
	a.cloud.watchOnce.Do(func() {
		go func() {
			t := time.NewTicker(cloudWatchEvery)
			defer t.Stop()
			for {
				select {
				case <-a.workerContext().Done():
					return
				case <-t.C:
					a.checkCloudSent()
				}
			}
		}()
	})
}

// checkCloudSent 查本机离线上传的去向：收回了提示一声，拒收了说原因。
func (a *App) checkCloudSent() {
	cc := a.cloudClient()
	if cc == nil {
		return
	}
	cloudSentMu.Lock()
	items := loadCloudSent()
	cloudSentMu.Unlock()
	var ops []string
	for _, it := range items {
		if it.Server == cc.InstallID {
			ops = append(ops, it.Op)
		}
	}
	if len(ops) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(a.workerContext(), 20*time.Second)
	states, err := cc.UploadStates(ctx, ops)
	cancel()
	if err != nil {
		return
	}
	cloudSentMu.Lock()
	defer cloudSentMu.Unlock()
	items = loadCloudSent()
	keep := items[:0]
	cut := time.Now().Add(-cloudSentKeep).Unix()
	for _, it := range items {
		s, ok := states[it.Op]
		switch {
		case it.Server != cc.InstallID:
			if it.At >= cut {
				keep = append(keep, it)
			}
		case ok && s.State == "landed":
			msg := "「" + it.Name + "」已被储存端收回"
			if s.LandedName != "" && s.LandedName != it.Name {
				msg += "（同名文件已在，另存为「" + s.LandedName + "」）"
			}
			a.emit("toast", map[string]any{"msg": msg, "err": false})
		case ok && s.State == "rejected":
			a.emit("toast", map[string]any{"msg": "储存端没有收下「" + it.Name + "」：" + s.Note, "err": true})
		case ok && s.State == "deleted":
		case it.At < cut:
		default:
			keep = append(keep, it)
		}
	}
	saveCloudSent(keep)
}

// ---------------------------------------------------------------- 界面接口

// CloudView 「云端」页需要的状态。
type CloudView struct {
	Available         bool                 `json:"available"` // 这台储存端开通了云端
	PermissionUnknown bool                 `json:"permissionUnknown,omitempty"`
	Message           string               `json:"message"`
	StorageOnline     bool                 `json:"storageOnline"`
	StorageSeenAt     string               `json:"storageSeenAt"`
	Quota             int64                `json:"quota"`
	Used              int64                `json:"used"`
	Shares            []pmcloud.CloudShare `json:"shares"`
	CanUpload         bool                 `json:"canUpload"`
	CanDownload       bool                 `json:"canDownload"`
	Notice            string               `json:"notice"` // 会员过期后的说明
	Traffic           *pmcloud.Traffic     `json:"traffic"`
}

// CloudStatus 云端是否可用、储存端最近一次在线、本机能看到的项目。force 跳过缓存。
func (a *App) CloudStatus(force bool) CloudView {
	cc := a.cloudClient()
	if cc == nil {
		return cloudStatusView(nil, errCloudIdentityMissing)
	}
	var st *pmcloud.Status
	var err error
	if force {
		ctx, cancel := context.WithTimeout(a.workerContext(), 10*time.Second)
		st, err = a.fetchCloudStatus(ctx, cc)
		cancel()
	} else {
		st, err = a.cachedCloudStatus(cc)
	}
	current := a.cloudClient()
	if current == nil {
		return cloudStatusView(nil, errCloudIdentityMissing)
	}
	if cloudStatusKey(current) != cloudStatusKey(cc) {
		return cloudStatusView(nil, nil)
	}
	return cloudStatusView(st, err)
}

func cloudStatusView(st *pmcloud.Status, err error) CloudView {
	if st == nil || !st.Enabled || err != nil {
		view := CloudView{Shares: []pmcloud.CloudShare{}}
		switch {
		case errors.Is(err, errCloudIdentityMissing):
			view.Message = errCloudIdentityMissing.Error()
		case pmcloud.IsCode(err, "TOKEN_INVALID"):
			view.Message = "请重新登录本站账号后使用云端"
		case pmcloud.IsCode(err, "FORBIDDEN"):
			view.Message = "本机没有这台储存端的云端访问权限"
		case pmcloud.IsCode(err, "CLOUD_OFF"), err == nil && st != nil:
			view.Message = "这台储存端还没开通云端"
		default:
			view.PermissionUnknown = true
			view.Message = "暂时无法确认云端权限，请稍后重试"
		}
		return view
	}
	shares := st.Shares
	if shares == nil {
		shares = []pmcloud.CloudShare{}
	}
	return CloudView{Available: true, StorageOnline: st.StorageOnline, StorageSeenAt: st.StorageSeenAt,
		Quota: st.Quota, Used: st.Used, Shares: shares,
		CanUpload: st.CanUpload == nil || *st.CanUpload, CanDownload: st.CanDownload == nil || *st.CanDownload, Notice: st.Notice, Traffic: st.Traffic}
}

// CloudList 云端某个目录。
func (a *App) CloudList(shareID, projectID, category, relDir string) (*pmcloud.Listing, error) {
	cc := a.cloudClient()
	if cc == nil {
		return nil, errors.New("登录本站账号后才能用云端")
	}
	ctx, cancel := context.WithTimeout(a.workerContext(), 20*time.Second)
	defer cancel()
	l, err := cc.List(ctx, shareID, projectID, category, relDir)
	if err != nil {
		return nil, err
	}
	if l.Dirs == nil {
		l.Dirs = []string{}
	}
	if l.Files == nil {
		l.Files = []pmcloud.CloudFile{}
	}
	return l, nil
}

// CloudCreateProject 储存端离线时在云端新建项目。建好就能往里传文件，储存端上线后自动在本地建出同名项目。
func (a *App) CloudCreateProject(shareID, name, typ string, categories []string) (*pmcloud.CloudProject, error) {
	cc := a.cloudClient()
	if cc == nil {
		return nil, errors.New("登录本站账号后才能用云端")
	}
	ctx, cancel := context.WithTimeout(a.workerContext(), 20*time.Second)
	defer cancel()
	p, err := cc.CreateProject(ctx, shareID, strings.TrimSpace(name), typ, categories)
	if err != nil {
		return nil, err
	}
	a.cloud.mu.Lock()
	a.cloud.statusAt = time.Time{} // 下次取状态重新问网站，列表里带上新项目
	a.cloud.mu.Unlock()
	return p, nil
}

// SwitchUploadToCloud 直传太慢、用户在提示里点了同意：这个上传改传云端（同一个任务接着传）。
// 储存端在线时要网站开放了在线云端上传、本月上传流量够剩下的大小。
func (a *App) SwitchUploadToCloud(id string, remaining int64) error {
	st, _ := a.cachedCloudStatus(a.cloudClient())
	if st == nil || !st.Enabled {
		return errors.New("这台储存端还没开通云端")
	}
	if st.CanUpload != nil && !*st.CanUpload {
		return errors.New("云端现在不能上传：" + st.Notice)
	}
	if st.StorageOnline {
		if st.Traffic == nil || !st.Traffic.OnlineEnabled {
			return errors.New("储存端在线时的云端上传还没开放")
		}
		if st.Traffic.UpLeft < remaining {
			return errors.New("本月云端上传流量不够，请机主在网站「储存端 · 项目云端」购买流量包")
		}
	}
	return a.q.SwitchToCloud(id)
}

// CloudPickUpload 选文件传到云端某个目录。储存端恢复后自动收回，同名的另存不覆盖。
func (a *App) CloudPickUpload(shareID, projectID, category, relDir string) (int, error) {
	paths, err := wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   "选择要传到云端的文件（储存端恢复后自动收回）",
		Filters: uploadFileFilters(),
	})
	if err != nil || len(paths) == 0 {
		return 0, err
	}
	ids, err := a.q.AddCloudUploads(paths, pmclient.UploadTarget{ShareID: shareID, ProjectID: projectID, Category: category, RelDir: relDir})
	return len(ids), err
}

// CloudDownload 选目录后从云端下载这些文件。
func (a *App) CloudDownload(files []pmcloud.CloudFile) (int, error) {
	if len(files) == 0 {
		return 0, errors.New("没有选中文件")
	}
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return 0, err
	}
	for _, f := range files {
		a.q.Add(pmclient.Task{Kind: "clouddl", Name: f.Name, CloudFile: f.ID, Size: f.Size, CloudSHA: f.SHA256, LocalPath: dir})
	}
	return len(files), nil
}
