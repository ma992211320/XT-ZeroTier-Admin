package store

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// CatalogItem 全局文件名目录的一条。与 proto.CatalogItem 字段对应。
type CatalogItem struct {
	Kind        string
	ShareID     string
	ShareName   string
	ProjectID   string
	ProjectName string
	Type        string
	Category    string
	Rel         string
	Name        string
	IsDir       bool
	ProjectRoot bool
	FileID      string
	AccountID   int
	searchName  string
	searchPath  string
}

type catalogJob struct {
	op      string
	id      string
	account int
	done    chan struct{}
}

type catalogState struct {
	mu                sync.Mutex
	rev               int
	items             []CatalogItem
	regularGeneration uint64
	scanItems         map[string][]CatalogItem
	scanGenerations   map[string]uint64
	scanPending       map[string]struct{}
	fullPending       bool
	fullRunning       bool
	refreshWake       chan struct{}
	refreshIdle       chan struct{}
}

func (s *Store) startCatalog() {
	s.catCh = make(chan catalogJob, 64)
	s.catCtx, s.catCancel = context.WithCancel(context.Background())
	s.catalog.rev = 1
	s.catalog.scanItems = make(map[string][]CatalogItem)
	s.catalog.scanGenerations = make(map[string]uint64)
	s.catalog.scanPending = make(map[string]struct{})
	s.catalog.refreshWake = make(chan struct{}, 1)
	go s.catalogLoop()
	go s.catalogRefreshLoop()
	go s.catalogRefreshTicker(catalogRefreshInterval)
}

func (s *Store) catalogLoop() {
	for {
		select {
		case <-s.catCtx.Done():
			return
		case job := <-s.catCh:
			s.runCatalogJob(job)
		}
	}
}

func (s *Store) runCatalogJob(job catalogJob) {
	switch job.op {
	case "project":
		s.refreshCatalogProject(job.id)
	case "drop":
		s.dropCatalogProject(job.id)
	case "share":
		s.refreshCatalogShare(job.id)
	case "dropShare":
		s.dropCatalogShare(job.id)
	case "drive":
		s.refreshCatalogDrive(job.account)
	case "sync":
		close(job.done)
	}
}

func (s *Store) noteCatalog(job catalogJob) {
	if s == nil || s.catCtx == nil || s.catCtx.Err() != nil {
		return
	}
	s.catalog.mu.Lock()
	s.catalog.regularGeneration++
	s.catalog.mu.Unlock()
	select {
	case s.catCh <- job:
	default:
		go func() {
			select {
			case s.catCh <- job:
			case <-s.catCtx.Done():
			}
		}()
	}
}

func (s *Store) noteCatalogRebuild() {
	s.scheduleCatalogRefresh(true)
}

func (s *Store) noteCatalogProject(id string) {
	if id == "" {
		return
	}
	s.noteCatalog(catalogJob{op: "project", id: id})
}

func (s *Store) noteCatalogDrop(id string) {
	if id == "" {
		return
	}
	s.noteCatalog(catalogJob{op: "drop", id: id})
}

func (s *Store) noteCatalogShare(id string) {
	if id == "" {
		return
	}
	s.noteCatalog(catalogJob{op: "share", id: id})
}

func (s *Store) noteCatalogScan(id string) {
	if id == "" {
		return
	}
	s.scanCounts.invalidate(id)
	s.scheduleScanRefresh(id, false, true)
}

// noteCatalogScanRebind retires results from a previous root immediately.
func (s *Store) noteCatalogScanRebind(id string) {
	s.scanCounts.invalidate(id)
	s.scheduleScanRefresh(id, true, true)
}

func (s *Store) noteCatalogDropShare(id string) {
	if id == "" {
		return
	}
	s.scanCounts.invalidate(id)
	s.scheduleScanRefresh(id, true, false)
	s.noteCatalog(catalogJob{op: "dropShare", id: id})
}

func (s *Store) noteCatalogDrive(accountID int) {
	if accountID <= 0 {
		return
	}
	s.noteCatalog(catalogJob{op: "drive", account: accountID})
}

// SyncCatalog 等到此前排进队列的目录更新做完。测试用来避免和后台更新赛跑。
func (s *Store) SyncCatalog() {
	if s == nil || s.catCtx == nil {
		return
	}
	done := make(chan struct{})
	select {
	case s.catCh <- catalogJob{op: "sync", done: done}:
	case <-s.catCtx.Done():
		return
	}
	select {
	case <-done:
	case <-s.catCtx.Done():
		return
	}
	s.catalog.mu.Lock()
	idle := s.catalog.refreshIdle
	s.catalog.mu.Unlock()
	if idle != nil {
		select {
		case <-idle:
		case <-s.catCtx.Done():
		}
	}
}

// CatalogRev 当前目录快照的版本。后台建立索引时先使用已发布的快照。
func (s *Store) CatalogRev() int {
	if s == nil {
		return 0
	}
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	return s.catalog.rev
}

// CatalogFor 返回这个人能看见的目录。网盘只含本人已验证账号。
func (s *Store) CatalogFor(d *Device) (int, []CatalogItem) {
	access := s.catalogAccess(d)
	rev, items, scanItems := s.catalogSnapshot()
	out := make([]CatalogItem, 0)
	for _, it := range items {
		if access.sees(it) {
			out = append(out, it)
		}
	}
	for shareID, entries := range scanItems {
		if access.seesShare(shareID) {
			out = append(out, entries[:min(len(entries), legacyCatalogScanLimit)]...)
		}
	}
	return rev, out
}

func (s *Store) catalogSnapshot() (int, []CatalogItem, map[string][]CatalogItem) {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	return s.catalog.rev, s.catalog.items, maps.Clone(s.catalog.scanItems)
}

type catalogAccess struct {
	device    *Device
	accountID int
	driveOn   bool
}

func (s *Store) catalogAccess(d *Device) catalogAccess {
	access := catalogAccess{device: d, driveOn: s.Settings().DriveOn()}
	if d != nil {
		access.accountID = d.VerifiedAccountID()
	}
	return access
}

func (a catalogAccess) sees(it CatalogItem) bool {
	if it.Kind == "drive" {
		return a.driveOn && a.accountID > 0 && it.AccountID == a.accountID
	}
	return a.seesShare(it.ShareID)
}

func (a catalogAccess) seesShare(id string) bool {
	if a.device == nil {
		return false
	}
	p := a.device.Can(id)
	return p.Download || p.Upload
}

type catalogProj struct {
	ShareID     string
	ShareName   string
	ShareDir    string
	ProjectID   string
	ProjectName string
	Type        string
	ProjDir     string
}

func (s *Store) refreshCatalogProject(id string) {
	projects := s.snapshotProjects("")
	var fresh []CatalogItem
	found := false
	for i := range projects {
		if projects[i].ProjectID == id {
			fresh = s.walkProject(projects[i])
			found = true
			break
		}
	}
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	prev := append([]CatalogItem(nil), s.catalog.items...)
	kept := make([]CatalogItem, 0, len(prev)+len(fresh))
	for _, it := range prev {
		if it.Kind == "project" && it.ProjectID == id {
			continue
		}
		kept = append(kept, it)
	}
	if found {
		kept = append(kept, fresh...)
	}
	s.catalog.items = kept
	s.catalog.rev++
}

func (s *Store) dropCatalogProject(id string) {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	prev := append([]CatalogItem(nil), s.catalog.items...)
	kept := make([]CatalogItem, 0, len(prev))
	for _, it := range prev {
		if it.Kind == "project" && it.ProjectID == id {
			continue
		}
		kept = append(kept, it)
	}
	s.catalog.items = kept
	s.catalog.rev++
}

func (s *Store) refreshCatalogShare(id string) {
	projects := s.snapshotProjects(id)
	var fresh []CatalogItem
	for _, p := range projects {
		fresh = append(fresh, s.walkProject(p)...)
	}
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	prev := append([]CatalogItem(nil), s.catalog.items...)
	kept := make([]CatalogItem, 0, len(prev)+len(fresh))
	for _, it := range prev {
		if it.Kind == "project" && it.ShareID == id {
			continue
		}
		kept = append(kept, it)
	}
	kept = append(kept, fresh...)
	s.catalog.items = kept
	s.catalog.rev++
}

func (s *Store) refreshCatalogDrive(accountID int) {
	items := s.walkDrive(accountID)
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	prev := append([]CatalogItem(nil), s.catalog.items...)
	kept := make([]CatalogItem, 0, len(prev)+len(items))
	for _, it := range prev {
		if it.Kind == "drive" && it.AccountID == accountID {
			continue
		}
		kept = append(kept, it)
	}
	kept = append(kept, items...)
	s.catalog.items = kept
	s.catalog.rev++
}

// Keep legacy no-query responses bounded per scan share. Keyword search uses the full index.
const legacyCatalogScanLimit = 30000

type catalogScan struct {
	ShareID   string
	ShareName string
	Root      string
}

func (s *Store) dropCatalogShare(id string) {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	prev := append([]CatalogItem(nil), s.catalog.items...)
	kept := make([]CatalogItem, 0, len(prev))
	for _, it := range prev {
		if it.ShareID == id {
			continue
		}
		kept = append(kept, it)
	}
	s.catalog.items = kept
	s.catalog.rev++
}

func (s *Store) snapshotScans(shareID string) []catalogScan {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []catalogScan
	for _, sh := range s.cfg.Shares {
		if !sh.IsScan() || strings.TrimSpace(sh.ExternalPath) == "" {
			continue
		}
		if shareID != "" && sh.ID != shareID {
			continue
		}
		out = append(out, catalogScan{ShareID: sh.ID, ShareName: sh.Name, Root: sh.ExternalPath})
	}
	return out
}

func collectScanCatalog(ctx context.Context, sc catalogScan) ([]CatalogItem, error) {
	var out []CatalogItem
	err := walkScanCatalog(ctx, sc, func(it CatalogItem) bool {
		out = append(out, it)
		return true
	})
	if err != nil {
		return nil, err
	}
	return prepareCatalogItems(out), nil
}

func walkScanCatalog(ctx context.Context, sc catalogScan, visit func(CatalogItem) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root := sc.Root
	return filepath.WalkDir(root, func(fp string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if fp == root {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return ErrScanPath
			}
			return nil
		}
		if err != nil && d != nil && d.IsDir() {
			return filepath.SkipDir
		}
		if err != nil {
			return nil
		}
		name := d.Name()
		if name == SysDir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if _, e := SanitizeName(name); e != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(root, fp)
		if e != nil {
			return nil
		}
		norm, e := NormRel(rel)
		if e != nil || norm == "" {
			return nil
		}
		if len(strings.Split(norm, "/")) > MaxScanDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		parent, base := splitNamePath(norm)
		if !visit(CatalogItem{
			Kind: "scan", ShareID: sc.ShareID, ShareName: sc.ShareName,
			Rel: parent, Name: base, IsDir: d.IsDir(),
			FileID: EncodeScanID(sc.ShareID, norm),
		}) {
			return filepath.SkipAll
		}
		return nil
	})
}

func (s *Store) snapshotProjects(shareID string) []catalogProj {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []catalogProj
	for _, p := range s.cfg.Projects {
		if shareID != "" && p.ShareID != shareID {
			continue
		}
		sh, err := s.shareByIDLocked(p.ShareID)
		if err != nil || sh.IsScan() {
			continue
		}
		out = append(out, catalogProj{
			ShareID: sh.ID, ShareName: sh.Name, ShareDir: sh.Dir,
			ProjectID: p.ID, ProjectName: p.Name, Type: p.Type, ProjDir: p.Dir,
		})
	}
	return out
}

func (s *Store) projectDisk(p catalogProj) string {
	parts := []string{s.root, p.ShareDir}
	parts = append(parts, splitStoredDir(p.ProjDir)...)
	return filepath.Join(parts...)
}

func (s *Store) walkProject(p catalogProj) []CatalogItem {
	root := s.projectDisk(p)
	out := []CatalogItem{{
		Kind: "project", ShareID: p.ShareID, ShareName: p.ShareName,
		ProjectID: p.ProjectID, ProjectName: p.ProjectName, Type: p.Type,
		Name: p.ProjectName, IsDir: true, ProjectRoot: true,
	}}
	_ = filepath.WalkDir(root, func(fp string, d fs.DirEntry, err error) error {
		if s.catCtx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if fp == root {
			return nil
		}
		name := d.Name()
		if name == SysDir || name == RootVersionDir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if _, e := SanitizeName(name); e != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(root, fp)
		if e != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		if len(parts) == 1 && name == ActivityLogName {
			return nil
		}
		if !d.IsDir() && hiddenSidecarInDir(filepath.Dir(fp), name) {
			return nil
		}
		item, ok := projectCatalogItem(p, parts, d.IsDir())
		if ok {
			out = append(out, item)
		}
		return nil
	})
	return prepareCatalogItems(out)
}

func projectCatalogItem(p catalogProj, parts []string, isDir bool) (CatalogItem, bool) {
	if len(parts) == 0 {
		return CatalogItem{}, false
	}
	item := CatalogItem{
		Kind: "project", ShareID: p.ShareID, ShareName: p.ShareName,
		ProjectID: p.ProjectID, ProjectName: p.ProjectName, Type: p.Type, IsDir: isDir,
	}
	if len(parts) == 1 {
		item.Name = parts[0]
		if isDir {
			item.FileID = EncodeFileIDAt(p.ShareID, p.ProjectID, parts[0], "", ".")
		} else {
			item.FileID = EncodeFileIDAt(p.ShareID, p.ProjectID, "", "", parts[0])
		}
		return item, true
	}
	item.Category = parts[0]
	rest := parts[1:]
	item.Name = rest[len(rest)-1]
	if len(rest) > 1 {
		item.Rel = strings.Join(rest[:len(rest)-1], "/")
	}
	if isDir {
		relDir := strings.Join(rest, "/")
		item.FileID = EncodeFileIDAt(p.ShareID, p.ProjectID, item.Category, relDir, ".")
	} else {
		item.FileID = EncodeFileIDAt(p.ShareID, p.ProjectID, item.Category, item.Rel, item.Name)
	}
	return item, true
}

func (s *Store) walkAllDrives() []CatalogItem {
	entries, err := os.ReadDir(s.driveRoot())
	if err != nil {
		return nil
	}
	var out []CatalogItem
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id, err := strconv.Atoi(e.Name())
		if err != nil || id <= 0 {
			continue
		}
		out = append(out, s.walkDrive(id)...)
	}
	return out
}

func (s *Store) walkDrive(accountID int) []CatalogItem {
	root, err := s.driveAccountDir(accountID)
	if err != nil {
		return nil
	}
	var out []CatalogItem
	_ = filepath.WalkDir(root, func(fp string, d fs.DirEntry, walkErr error) error {
		if s.catCtx.Err() != nil {
			return filepath.SkipAll
		}
		if walkErr != nil {
			return nil
		}
		if fp == root {
			return nil
		}
		if IsDriveJunk(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, fp)
		if err != nil {
			return nil
		}
		norm, err := NormRel(rel)
		if err != nil || norm == "" {
			return nil
		}
		parent, name := splitNamePath(norm)
		out = append(out, CatalogItem{
			Kind: "drive", AccountID: accountID, Rel: parent, Name: name,
			IsDir: d.IsDir(), FileID: norm,
		})
		return nil
	})
	return prepareCatalogItems(out)
}
