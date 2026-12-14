package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
)

// 项目云端（测试版）。储存端这一侧做三件事：
//  1. 把项目目录结构报给网站，用户端离线时才知道能往哪儿传；
//  2. 拉回用户端离线期间传到云端的文件，落盘后回执，网站随即删掉云端那份；
//  3. 机主开了「云端保留」的项目，把本地最新版推一份上去，离线时也能下载。
// 本地始终为准：先收云端的新文件，再推本地的镜像，顺序不能反。

const (
	cloudEvery        = 30 * time.Second
	cloudIdleEvery    = 5 * time.Minute // 没开通时少问几次
	cloudProjResend   = 10 * time.Minute
	cloudMirrorEvery  = 5 * time.Minute
	cloudMirrorSettle = time.Minute // 刚改过的文件可能还在写，等一会儿再推
	cloudLedgerKeep   = 30 * 24 * time.Hour
)

type cloudSync struct {
	runMu    sync.Mutex
	mirrorMu sync.Mutex

	mu         sync.Mutex
	nextAt     time.Time
	projHash   string
	projSentAt time.Time
	mirrorAt   time.Time
	retain     []string
}

func (rt *Runtime) cloudDir(parts ...string) string {
	return rt.st.SysPath(append([]string{"cloud"}, parts...)...)
}

func (rt *Runtime) cloudAPI() (*pmcloud.Storage, bool) {
	f, err := license.Load(rt.st.Root())
	if err != nil || f == nil || f.RefreshToken == "" || f.InstallID == "" {
		return nil, false
	}
	return &pmcloud.Storage{
		API:       pmcloud.API{Base: rt.panelBase(), HTTP: &http.Client{Timeout: 30 * time.Second}},
		InstallID: f.InstallID,
		Refresh:   f.RefreshToken,
	}, true
}

// runCloudSyncOnce 由 maintain 每 15 秒叫一次，自己按节奏决定做不做。
func (rt *Runtime) runCloudSyncOnce() {
	c := &rt.cloud
	if !c.runMu.TryLock() {
		return
	}
	defer c.runMu.Unlock()
	c.mu.Lock()
	if time.Now().Before(c.nextAt) {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	api, ok := rt.cloudAPI()
	if !ok {
		rt.cloudNext(cloudIdleEvery)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	snap, hash := rt.cloudProjects()
	c.mu.Lock()
	send := hash != c.projHash || time.Since(c.projSentAt) > cloudProjResend
	c.mu.Unlock()
	var body []pmcloud.ProjectSnap
	if send {
		body = snap
	}
	res, err := api.Sync(ctx, body)
	if err != nil {
		if pmcloud.IsCode(err, "NOT_SUPPORTED") || pmcloud.IsCode(err, "TOKEN_INVALID") {
			rt.cloudNext(cloudIdleEvery)
			return
		}
		log.Printf("项目云端同步失败: %v", err)
		rt.cloudNext(cloudEvery)
		return
	}
	if !res.Enabled {
		rt.cloudNext(cloudIdleEvery)
		return
	}
	c.mu.Lock()
	if send {
		c.projHash, c.projSentAt = hash, time.Now()
	}
	c.retain = res.RetainProjects
	c.mu.Unlock()
	rt.cloudNext(cloudEvery)

	// 先把离线新建的项目建出来；它们的文件网站要等回执后才下发
	for _, cp := range res.CreateProjects {
		rt.cloudCreateProject(ctx, api, cp)
	}
	for _, l := range res.Land {
		select {
		case <-rt.stop:
			return // 剩下的下次启动接着收
		default:
		}
		rt.cloudLand(api, l)
	}
	if len(res.Land) == 0 {
		rt.cleanCloudInbox(nil)
	}
	go rt.cloudMirrorMaybe(api, res.RetainProjects)
}

// cloudCreateProject 按云端给的 ID 建离线新建的项目。共享没了、是扫描共享、不许新建这类改不了的情况回执拒绝；
// 本地已有同名项目就并过去（补上缺的分类），网站把离线上传改投那个项目；磁盘出错之类的不回执，下轮再试。
func (rt *Runtime) cloudCreateProject(ctx context.Context, api *pmcloud.Storage, cp pmcloud.CreateProject) {
	refuse := func(reason string) {
		if err := api.ProjectCreated(ctx, cp.ProjectID, false, "", reason); err != nil {
			log.Printf("离线新建项目回执失败: %v", err)
		}
	}
	sh, err := rt.st.ShareByID(cp.ShareID)
	if err != nil {
		refuse("共享已不存在")
		return
	}
	if sh.IsScan() {
		refuse("扫描共享不能新建项目")
		return
	}
	by := strings.TrimSpace(cp.By)
	if by == "" {
		by = "离线用户"
	}
	p, existing, err := rt.st.CreateProjectFromCloud(cp.ProjectID, cp.ShareID, cp.Name, cp.Categories, by, cp.DeviceID, cp.Type)
	if err == nil && !existing && sh.NoCreate {
		// 离线期间共享改成了不许新建：建出来的不留，拒收
		_ = rt.st.DeleteProject(p.ID, "系统", "")
		refuse("该共享不允许新建项目")
		return
	}
	if err != nil {
		var reason string
		switch {
		case errors.Is(err, store.ErrNotFound):
			reason = "共享已不存在"
		case errors.Is(err, store.ErrEmptyName), errors.Is(err, store.ErrNameTooLong), errors.Is(err, store.ErrBadName), errors.Is(err, store.ErrReservedName),
			strings.Contains(err.Error(), "不在共享"), strings.Contains(err.Error(), "项目 ID 无效"):
			reason = err.Error()
		}
		if reason != "" {
			refuse(reason)
			return
		}
		log.Printf("离线新建项目「%s」失败，下次再试: %v", cp.Name, err)
		return
	}
	existingID := ""
	if existing {
		existingID = p.ID
		for _, c := range cp.Categories {
			if !containsStr(p.Categories, c) {
				_ = rt.st.AddCategory(p.ID, c)
			}
		}
	} else {
		rt.st.Audit(store.AuditEntry{Device: cp.DeviceID, Who: by, Action: "create-project", Target: p.Name, Result: "离线时在云端新建"})
	}
	if err := api.ProjectCreated(ctx, cp.ProjectID, true, existingID, ""); err != nil {
		log.Printf("离线新建项目回执失败，下次再报: %v", err)
	}
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// cloudArchive 项目已存档：先收回这个项目在云端等接收的文件，都收完了再关云端保留（网站随即删云端快照）。
func (rt *Runtime) cloudArchive(projectID string) error {
	api, ok := rt.cloudAPI()
	if !ok {
		return errors.New("储存端还没绑定网站账号")
	}
	rt.cloud.runMu.Lock() // 别和定时同步同时收同一批文件
	defer rt.cloud.runMu.Unlock()
	pending := func() ([]pmcloud.Landing, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		res, err := api.Sync(ctx, nil)
		if err != nil {
			return nil, err
		}
		if !res.Enabled {
			return nil, errors.New("这台储存端没开通云端")
		}
		var out []pmcloud.Landing
		for _, l := range res.Land {
			if l.ProjectID == projectID {
				out = append(out, l)
			}
		}
		return out, nil
	}
	list, err := pending()
	if err != nil {
		return err
	}
	for _, l := range list {
		rt.cloudLand(api, l)
	}
	if len(list) > 0 {
		if list, err = pending(); err != nil {
			return err
		}
		if len(list) > 0 {
			return fmt.Errorf("云端还有 %d 个文件没取回本地，稍后再试", len(list))
		}
	}
	off := false
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	st, err := api.Retain(ctx, projectID, &off)
	if err != nil {
		return err
	}
	rt.cloud.mu.Lock()
	rt.cloud.retain = st.Projects
	rt.cloud.mu.Unlock()
	return nil
}

func (rt *Runtime) cloudNext(d time.Duration) {
	rt.cloud.mu.Lock()
	rt.cloud.nextAt = time.Now().Add(d)
	rt.cloud.mu.Unlock()
}

// cloudProjects 项目共享下所有项目及其分类，附内容哈希，没变就不重复上报。
func (rt *Runtime) cloudProjects() ([]pmcloud.ProjectSnap, string) {
	out := []pmcloud.ProjectSnap{}
	for _, sh := range rt.st.ListShares() {
		if sh.IsScan() {
			continue
		}
		for _, p := range rt.st.ListProjects(sh.ID) {
			cats := append([]string{}, p.Categories...)
			out = append(out, pmcloud.ProjectSnap{ShareID: sh.ID, ProjectID: p.ID, Name: p.Name, Categories: cats})
		}
	}
	b, _ := json.Marshal(out)
	sum := sha256.Sum256(b)
	return out, hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------- 接收离线上传

// cloudLedger 已落盘的离线上传：操作 ID → 落盘名。回执丢了重发时据此直接回执，不会再落一份。
type cloudLedger map[string]cloudLedgerItem

type cloudLedgerItem struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
}

func (rt *Runtime) loadCloudLedger() cloudLedger {
	m := cloudLedger{}
	if b, err := os.ReadFile(rt.cloudDir("landed.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (rt *Runtime) saveCloudLedger(m cloudLedger) error {
	cut := time.Now().Add(-cloudLedgerKeep).Unix()
	for k, v := range m {
		if v.At < cut {
			delete(m, k)
		}
	}
	b, _ := json.Marshal(m)
	path := rt.cloudDir("landed.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (rt *Runtime) cloudLand(api *pmcloud.Storage, l pmcloud.Landing) {
	// 按 100KB/s 的最低速度留时间，断了下一轮从断点续
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute+time.Duration(l.Size/(100<<10))*time.Second)
	defer cancel()
	go func() {
		select {
		case <-rt.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	ledger := rt.loadCloudLedger()
	if it, ok := ledger[l.OpID]; ok {
		if err := api.Landed(ctx, l.FileID, true, it.Name, l.SHA256, ""); err != nil {
			log.Printf("离线上传回执失败（%s）: %v", l.Name, err)
		}
		return
	}
	inbox := rt.cloudDir("inbox")
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		log.Printf("建云端收件目录失败: %v", err)
		return
	}
	tmp := filepath.Join(inbox, l.OpID)
	err := pmcloud.Download(ctx, &http.Client{}, func(ctx context.Context) (*http.Request, error) {
		return api.FetchRequest(ctx, l.FileID)
	}, tmp, l.Size, l.SHA256, nil)
	if err != nil {
		log.Printf("拉取离线上传失败（%s）: %v", l.Name, err)
		return
	}
	name, err := rt.srv.ImportCloudFile(srv.CloudImport{
		OpID: l.OpID, ShareID: l.ShareID, ProjectID: l.ProjectID, Category: l.Category, RelDir: l.RelDir,
		Name: l.Name, Size: l.Size, SHA256: l.SHA256, Path: tmp, By: l.By, DeviceID: l.DeviceID,
		UploadedAt: l.UploadedAt, Online: l.Metered,
	})
	var rej *srv.ErrCloudReject
	if errors.As(err, &rej) {
		_ = os.Remove(tmp)
		log.Printf("拒收离线上传（%s）: %s", l.Name, rej.Reason)
		if err := api.Landed(ctx, l.FileID, false, "", l.SHA256, rej.Reason); err != nil {
			log.Printf("拒收回执失败（%s）: %v", l.Name, err)
		}
		return
	}
	if err != nil {
		log.Printf("离线上传落盘失败，下轮重试（%s）: %v", l.Name, err)
		return
	}
	ledger[l.OpID] = cloudLedgerItem{Name: name, At: time.Now().Unix()}
	if err := rt.saveCloudLedger(ledger); err != nil {
		log.Printf("记录离线上传失败: %v", err)
	}
	_ = os.Remove(tmp)
	log.Printf("已接收离线上传：%s/%s → %s（%s）", l.Category, joinRel(l.RelDir, l.Name), name, l.By)
	if err := api.Landed(ctx, l.FileID, true, name, l.SHA256, ""); err != nil {
		log.Printf("离线上传回执失败，下轮重发（%s）: %v", l.Name, err)
	}
}

// cleanCloudInbox 没有待接收任务时清掉残留的半截下载。
func (rt *Runtime) cleanCloudInbox(keep map[string]bool) {
	ents, err := os.ReadDir(rt.cloudDir("inbox"))
	if err != nil {
		return
	}
	for _, e := range ents {
		if keep[strings.TrimSuffix(e.Name(), ".part")] {
			continue
		}
		_ = os.Remove(filepath.Join(rt.cloudDir("inbox"), e.Name()))
	}
}

func joinRel(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

// ---------------------------------------------------------------- 云端保留镜像

// mirrorCacheItem 本地文件内容哈希缓存，大小和修改时间不变就不重算。
type mirrorCacheItem struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
	SHA   string `json:"sha"`
	OpID  string `json:"op,omitempty"` // 正在推的上传，断了下次接着传
	OpSHA string `json:"opSha,omitempty"`
}

func (rt *Runtime) loadMirrorCache() map[string]mirrorCacheItem {
	m := map[string]mirrorCacheItem{}
	if b, err := os.ReadFile(rt.cloudDir("mirror-cache.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (rt *Runtime) saveMirrorCache(m map[string]mirrorCacheItem) {
	b, _ := json.Marshal(m)
	path := rt.cloudDir("mirror-cache.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

type localFile struct {
	category, rel, name, path string
	size                      int64
	mtime                     time.Time
}

func mirrorKey(category, rel, name string) string { return category + "\x00" + rel + "\x00" + name }

// cloudMirrorMaybe 每 5 分钟比对一次云端保留项目，同一时间只跑一份。
func (rt *Runtime) cloudMirrorMaybe(api *pmcloud.Storage, retain []string) {
	c := &rt.cloud
	if len(retain) == 0 {
		return
	}
	c.mu.Lock()
	due := time.Since(c.mirrorAt) >= cloudMirrorEvery
	c.mu.Unlock()
	if !due || !c.mirrorMu.TryLock() {
		return
	}
	defer c.mirrorMu.Unlock()
	defer func() {
		c.mu.Lock()
		c.mirrorAt = time.Now()
		c.mu.Unlock()
	}()
	cache := rt.loadMirrorCache()
	defer rt.saveMirrorCache(cache)
	for _, pid := range retain {
		select {
		case <-rt.stop:
			return
		default:
		}
		if err := rt.mirrorProject(api, pid, cache); err != nil {
			log.Printf("云端保留同步失败（项目 %s）: %v", pid, err)
			if pmcloud.IsCode(err, "QUOTA_EXCEEDED") {
				return
			}
		}
	}
}

func (rt *Runtime) mirrorProject(api *pmcloud.Storage, projectID string, cache map[string]mirrorCacheItem) error {
	p, err := rt.st.ProjectByID(projectID)
	if err != nil {
		return nil // 项目刚被删，网站下一轮就知道了
	}
	sh, err := rt.st.ShareByID(p.ShareID)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	remote, err := api.MirrorList(ctx, projectID)
	cancel()
	if err != nil {
		return err
	}
	byKey := map[string]pmcloud.MirrorFile{}
	for _, f := range remote {
		byKey[mirrorKey(f.Category, f.RelDir, f.Name)] = f
	}

	// 项目目录读不到（硬盘掉线、盘符变了、没权限）时什么都不能删，否则整套镜像会被当成本地已删
	if st, err := os.Stat(rt.st.ProjectPath(sh, p)); err != nil || !st.IsDir() {
		return fmt.Errorf("项目目录读不到，这轮不比对: %v", err)
	}
	var locals []localFile
	var walkErr error
	for _, cat := range p.Categories {
		if err := rt.walkCategory(sh, p, cat, "", &locals); err != nil && walkErr == nil {
			walkErr = err
		}
	}
	sort.Slice(locals, func(i, j int) bool { return locals[i].path < locals[j].path })

	seen := map[string]bool{}
	for _, lf := range locals {
		select {
		case <-rt.stop:
			return nil
		default:
		}
		k := mirrorKey(lf.category, lf.rel, lf.name)
		seen[k] = true
		if time.Since(lf.mtime) < cloudMirrorSettle {
			continue
		}
		sum, err := cachedSHA(cache, lf)
		if err != nil {
			continue // 文件被占用等，下次再说
		}
		if r, ok := byKey[k]; ok && r.Size == lf.size && strings.EqualFold(r.SHA256, sum) {
			continue
		}
		if err := rt.pushMirror(api, sh.ID, projectID, lf, sum, cache); err != nil {
			if pmcloud.IsCode(err, "QUOTA_EXCEEDED") || pmcloud.IsCode(err, "INVALID_INPUT") && strings.Contains(err.Error(), "没开云端保留") {
				return err
			}
			log.Printf("推送云端副本失败（%s）: %v", lf.name, err)
		}
	}
	if walkErr != nil {
		return fmt.Errorf("本地目录没读全，这轮不撤云端副本: %w", walkErr)
	}
	var gone []int64
	for k, r := range byKey {
		if !seen[k] {
			gone = append(gone, r.FileID)
		}
	}
	if len(gone) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return api.MirrorDrop(ctx, gone)
	}
	return nil
}

// walkCategory 递归列出分类下的可见文件（版本旁路、系统目录由 ListDir 过滤）。
// 有目录或文件读不到就返回错误，调用方据此不撤云端副本；子目录出错也会继续扫其余部分。
func (rt *Runtime) walkCategory(sh *store.Share, p *store.Project, category, rel string, out *[]localFile) error {
	items, err := rt.st.ListDir(p.ID, category, rel)
	if err != nil {
		return err
	}
	dir, err := rt.st.CategoryRelPath(sh, p, category, rel)
	if err != nil {
		return err
	}
	var firstErr error
	for _, it := range items {
		if it.IsDir {
			if err := rt.walkCategory(sh, p, category, joinRel(rel, it.Name), out); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		path := filepath.Join(dir, it.Name)
		st, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // 刚被删掉，确实没了
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !st.Mode().IsRegular() {
			continue
		}
		*out = append(*out, localFile{category: category, rel: rel, name: it.Name, path: path, size: st.Size(), mtime: st.ModTime()})
	}
	return firstErr
}

func cachedSHA(cache map[string]mirrorCacheItem, lf localFile) (string, error) {
	it, ok := cache[lf.path]
	if ok && it.Size == lf.size && it.MTime == lf.mtime.UnixNano() && it.SHA != "" {
		return it.SHA, nil
	}
	sum, err := pmcloud.FileSHA256(lf.path)
	if err != nil {
		return "", err
	}
	it.Size, it.MTime, it.SHA = lf.size, lf.mtime.UnixNano(), sum
	cache[lf.path] = it
	return sum, nil
}

func (rt *Runtime) pushMirror(api *pmcloud.Storage, shareID, projectID string, lf localFile, sum string, cache map[string]mirrorCacheItem) error {
	it := cache[lf.path]
	if it.OpID == "" || it.OpSHA != sum {
		it.OpID, it.OpSHA = pmcloud.NewOpID(), sum
		cache[lf.path] = it
		rt.saveMirrorCache(cache)
	}
	req := pmcloud.UploadReq{
		Target: pmcloud.Target{ShareID: shareID, ProjectID: projectID, Category: lf.category, RelDir: lf.rel, Name: lf.name},
		OpID:   it.OpID, Size: lf.size, SHA256: sum,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-rt.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	for attempt := 0; attempt < 3; attempt++ {
		plan, err := api.MirrorInit(ctx, req)
		if err != nil {
			if pmcloud.IsCode(err, "UPLOAD_EXPIRED") {
				it.OpID = pmcloud.NewOpID()
				cache[lf.path] = it
				req.OpID = it.OpID
				continue
			}
			return err
		}
		if !plan.Done {
			err = pmcloud.PutParts(ctx, lf.path, lf.size, *plan, nil)
			if errors.Is(err, pmcloud.ErrURLExpired) {
				continue
			}
			if err != nil {
				return err
			}
			if err := api.MirrorComplete(ctx, plan.FileID); err != nil {
				if pmcloud.IsCode(err, "UPLOAD_EXPIRED") {
					it.OpID = pmcloud.NewOpID()
					cache[lf.path] = it
					req.OpID = it.OpID
					continue
				}
				return err
			}
		}
		it.OpID, it.OpSHA = "", ""
		cache[lf.path] = it
		log.Printf("已推送云端副本：%s/%s", lf.category, joinRel(lf.rel, lf.name))
		return nil
	}
	return errors.New("多次重试仍未传完，下次继续")
}
