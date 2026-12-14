// Package placefs 把储存端的共享树暴露成虚拟文件系统，
// 供本机 WebDAV 给资源管理器当「网络位置」用。
//
// 读写仍走用户端已有 API，不绕过权限、版本库、扫描和审计。
// 项目共享不允许在资源管理器里建项目或删项目。
// 项目根与分类内都可以建文件夹、传文件、改名、删文件和文件夹（删整夹进回收站）。
// 扫描共享按相对路径展开多层文件夹，允许建夹、改名；删除仅文件或空目录。
package placefs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"pinming-projects/internal/proto"
)

// UploadDest 上传落点（分类目录内的文件）。
type UploadDest struct {
	ShareID   string
	ProjectID string
	Category  string
	ScanPath  string
	RelDir    string
}

// Backend 用户端已有的浏览与传输能力。
type Backend interface {
	Shares(ctx context.Context) ([]proto.Share, error)
	Projects(shareID string) ([]proto.Project, error)
	Files(projectID, category, relDir string) ([]proto.FileItem, error)
	MkdirCategory(projectID, category, relDir, name string) error
	ScanList(ctx context.Context, shareID, rel string) ([]proto.ScanEntry, error)
	ScanMkdir(shareID, rel, name string) error
	ScanRename(shareID, rel, oldName, newName string) error
	ScanDelete(id string) error
	OpenDownload(ctx context.Context, fileID string) (io.ReadCloser, int64, error)
	// OpenDownloadAt 从 offset 起读，给资源管理器按需分段拉取用。
	OpenDownloadAt(ctx context.Context, fileID string, offset int64) (io.ReadCloser, int64, error)
	UploadPath(ctx context.Context, localPath string, dest UploadDest) error
	DeleteFile(fileID string) error
	RenameFile(fileID, name string) error
}

// FS 实现 webdav.FileSystem。
type FS struct {
	Backend Backend

	mu              sync.Mutex
	shares          []proto.Share
	sharesAt        time.Time
	projects        map[string]projCache
	files           map[string]fileCache
	scans           map[string]scanCache
	cacheTTL        time.Duration
	routeSeen       bool
	cloudRoute      bool
	routeGeneration uint64
}

type scanCache struct {
	at     time.Time
	list   []proto.ScanEntry
	byName map[string]proto.ScanEntry
}

type projCache struct {
	at   time.Time
	list []proto.Project
}

type fileCache struct {
	at   time.Time
	list []proto.FileItem
}

// New 建虚拟文件系统。
func New(b Backend) *FS {
	return &FS{
		Backend:  b,
		projects: map[string]projCache{},
		files:    map[string]fileCache{},
		scans:    map[string]scanCache{},
		cacheTTL: 2 * time.Second,
	}
}

func splitPath(name string) []string {
	name = path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	if name == "/" || name == "." {
		return nil
	}
	return strings.Split(strings.Trim(name, "/"), "/")
}

type nodeKind int

const (
	kindRoot nodeKind = iota
	kindShare
	kindType
	kindProject
	kindCategory
	kindScanDir
	kindFile
)

var errUseClientNewProject = errors.New("请在用户端新建项目")

type node struct {
	kind     nodeKind
	name     string
	share    proto.Share
	project  proto.Project
	bizType  string
	category string
	relDir   string
	scanRel  string
	file     proto.FileItem
	exists   bool
}

func (fs *FS) resolve(ctx context.Context, name string) (node, error) {
	parts := splitPath(name)
	n := node{kind: kindRoot, name: "/", exists: true}
	if len(parts) == 0 {
		return n, nil
	}
	shares, err := fs.listShares(ctx)
	if err != nil {
		return n, err
	}
	sh, ok := findShare(shares, parts[0])
	if !ok {
		return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
	}
	n = node{kind: kindShare, name: sh.Name, share: sh, exists: true}
	if len(parts) == 1 {
		return n, nil
	}
	if sh.Kind == "scan" {
		return fs.resolveScan(ctx, name, sh, parts[1:])
	}
	projs, err := fs.listProjects(sh.ID)
	if err != nil {
		return n, err
	}
	if p, ok := findUntypedProject(projs, parts[1]); ok {
		return fs.resolveProject(name, sh, p, parts[2:])
	}
	if hasOccupiedType(projs, parts[1]) {
		n = node{kind: kindType, name: parts[1], share: sh, bizType: parts[1], exists: true}
		if len(parts) == 2 {
			return n, nil
		}
		p, ok := findTypedProject(projs, parts[1], parts[2])
		if !ok {
			return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		return fs.resolveProject(name, sh, p, parts[3:])
	}
	return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
}

func (fs *FS) resolveProject(name string, sh proto.Share, p proto.Project, rest []string) (node, error) {
	n := node{kind: kindProject, name: p.Name, share: sh, project: p, bizType: p.Type, exists: true}
	if len(rest) == 0 {
		return n, nil
	}
	rootItems, err := fs.listFiles(p.ID, "", "")
	if err != nil {
		return n, err
	}
	ent, inRoot := findFile(rootItems, rest[0])
	isCat := hasCategory(p, rest[0]) || (inRoot && ent.IsDir)
	if len(rest) == 1 {
		if isCat {
			return node{
				kind: kindCategory, name: rest[0], share: sh, project: p,
				category: rest[0], exists: true, file: ent,
			}, nil
		}
		return node{
			kind: kindFile, name: rest[0], share: sh, project: p, category: "",
			exists: inRoot && !ent.IsDir, file: proto.FileItem{ID: ent.ID, Name: rest[0], Size: ent.Size, ModTime: ent.ModTime},
		}, nil
	}
	if !isCat {
		return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
	}
	cat := rest[0]
	n = node{kind: kindCategory, name: cat, share: sh, project: p, category: cat, exists: true}
	rel := ""
	for i, part := range rest[1:] {
		items, err := fs.listFiles(p.ID, cat, rel)
		if err != nil {
			return n, err
		}
		last := i == len(rest[1:])-1
		ent, ok := findFile(items, part)
		child := part
		if rel != "" {
			child = rel + "/" + part
		}
		if !ok {
			if last {
				return node{
					kind: kindFile, name: part, share: sh, project: p, category: cat,
					relDir: rel, exists: false, file: proto.FileItem{Name: part},
				}, nil
			}
			return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		if ent.IsDir {
			n = node{
				kind: kindCategory, name: part, share: sh, project: p,
				category: cat, relDir: child, exists: true,
			}
			rel = child
			continue
		}
		if !last {
			return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		return node{
			kind: kindFile, name: part, share: sh, project: p, category: cat,
			relDir: rel, exists: true, file: ent,
		}, nil
	}
	return n, nil
}

func (fs *FS) resolveScan(ctx context.Context, name string, sh proto.Share, parts []string) (node, error) {
	n := node{kind: kindScanDir, name: sh.Name, share: sh, exists: true, scanRel: ""}
	rel := ""
	for i, part := range parts {
		ents, err := fs.listScan(ctx, sh.ID, rel)
		if err != nil {
			return n, err
		}
		ent, ok := ents.byName[part]
		last := i == len(parts)-1
		child := part
		if rel != "" {
			child = rel + "/" + part
		}
		if !ok {
			if last {
				n = node{
					kind: kindFile, name: part, share: sh, scanRel: rel, exists: false,
					file: proto.FileItem{Name: part},
				}
				return n, nil
			}
			return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		if ent.IsDir {
			n = node{kind: kindScanDir, name: part, share: sh, scanRel: child, exists: true}
			rel = child
			continue
		}
		if !last {
			return n, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		n = node{
			kind: kindFile, name: part, share: sh, scanRel: rel, exists: true,
			file: proto.FileItem{ID: ent.ID, Name: ent.Name, Size: ent.Size, ModTime: ent.ModTime},
		}
		return n, nil
	}
	return n, nil
}

func (fs *FS) listScan(ctx context.Context, shareID, rel string) (scanCache, error) {
	if err := ctx.Err(); err != nil {
		return scanCache{}, err
	}
	key := shareID + "\x00" + rel
	snapshot, _ := ctx.Value(propfindKey{}).(*propfindSnapshot)
	if snapshot != nil {
		if listing, ok := snapshot.scans[key]; ok {
			return listing, nil
		}
	}
	listing, err := fs.loadScan(ctx, key, shareID, rel)
	if err == nil && snapshot != nil {
		snapshot.scans[key] = listing
	}
	return listing, err
}

func (fs *FS) loadScan(ctx context.Context, key, shareID, rel string) (scanCache, error) {
	generation := fs.refreshPlaceRoute()
	fs.mu.Lock()
	if c, ok := fs.scans[key]; ok && !fs.cloudRoute && fs.cacheTTL > 0 && time.Since(c.at) < fs.cacheTTL {
		fs.mu.Unlock()
		return c, nil
	}
	fs.mu.Unlock()
	list, err := fs.Backend.ScanList(ctx, shareID, rel)
	if err != nil {
		return scanCache{}, err
	}
	byName := make(map[string]proto.ScanEntry, len(list))
	for _, ent := range list {
		byName[ent.Name] = ent
	}
	listing := scanCache{at: time.Now(), list: list, byName: byName}
	fs.mu.Lock()
	for k, cached := range fs.scans {
		if listing.at.Sub(cached.at) >= fs.cacheTTL {
			delete(fs.scans, k)
		}
	}
	if fs.routeGeneration == generation && !fs.cloudRoute {
		fs.scans[key] = listing
	}
	fs.mu.Unlock()
	return listing, nil
}

func (fs *FS) invalidateScan(shareID, rel string) {
	fs.mu.Lock()
	delete(fs.scans, shareID+"\x00"+rel)
	fs.mu.Unlock()
}

func findShare(list []proto.Share, name string) (proto.Share, bool) {
	for _, s := range list {
		if s.Name == name {
			return s, true
		}
	}
	return proto.Share{}, false
}

func findUntypedProject(list []proto.Project, name string) (proto.Project, bool) {
	for _, p := range list {
		if p.Type == "" && p.Name == name {
			return p, true
		}
	}
	return proto.Project{}, false
}

func findTypedProject(list []proto.Project, typ, name string) (proto.Project, bool) {
	for _, p := range list {
		if p.Type == typ && p.Name == name {
			return p, true
		}
	}
	return proto.Project{}, false
}

func hasOccupiedType(list []proto.Project, typ string) bool {
	for _, p := range list {
		if p.Type == typ {
			return true
		}
	}
	return false
}

func findFile(list []proto.FileItem, name string) (proto.FileItem, bool) {
	for _, f := range list {
		if f.Name == name {
			return f, true
		}
	}
	return proto.FileItem{}, false
}

func hasCategory(p proto.Project, cat string) bool {
	for _, c := range p.Categories {
		if c == cat {
			return true
		}
	}
	return false
}

func (fs *FS) listShares(ctx context.Context) ([]proto.Share, error) {
	snapshot, _ := ctx.Value(propfindKey{}).(*propfindSnapshot)
	if snapshot != nil && snapshot.shares != nil {
		return snapshot.shares, nil
	}
	list, err := fs.loadShares(ctx)
	if err == nil && snapshot != nil {
		snapshot.shares = list
	}
	return list, err
}

func (fs *FS) loadShares(ctx context.Context) ([]proto.Share, error) {
	generation := fs.refreshPlaceRoute()
	fs.mu.Lock()
	if !fs.cloudRoute && fs.cacheTTL > 0 && time.Since(fs.sharesAt) < fs.cacheTTL && fs.shares != nil {
		out := fs.shares
		fs.mu.Unlock()
		return out, nil
	}
	fs.mu.Unlock()
	list, err := fs.Backend.Shares(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []proto.Share{}
	}
	fs.mu.Lock()
	if fs.routeGeneration == generation && !fs.cloudRoute {
		fs.shares = list
		fs.sharesAt = time.Now()
	}
	fs.mu.Unlock()
	return list, nil
}

func (fs *FS) listProjects(shareID string) ([]proto.Project, error) {
	fs.mu.Lock()
	if c, ok := fs.projects[shareID]; ok && fs.cacheTTL > 0 && time.Since(c.at) < fs.cacheTTL {
		out := c.list
		fs.mu.Unlock()
		return out, nil
	}
	fs.mu.Unlock()
	list, err := fs.Backend.Projects(shareID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []proto.Project{}
	}
	fs.mu.Lock()
	fs.projects[shareID] = projCache{at: time.Now(), list: list}
	fs.mu.Unlock()
	return list, nil
}

func (fs *FS) listFiles(projectID, category, relDir string) ([]proto.FileItem, error) {
	key := projectID + "\x00" + category + "\x00" + relDir
	fs.mu.Lock()
	if c, ok := fs.files[key]; ok && fs.cacheTTL > 0 && time.Since(c.at) < fs.cacheTTL {
		out := c.list
		fs.mu.Unlock()
		return out, nil
	}
	fs.mu.Unlock()
	list, err := fs.Backend.Files(projectID, category, relDir)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []proto.FileItem{}
	}
	fs.mu.Lock()
	fs.files[key] = fileCache{at: time.Now(), list: list}
	fs.mu.Unlock()
	return list, nil
}

func (fs *FS) invalidateFiles(projectID, category string) {
	prefix := projectID + "\x00" + category
	if category == "" {
		prefix = projectID + "\x00"
	}
	fs.mu.Lock()
	for k := range fs.files {
		if strings.HasPrefix(k, prefix) {
			delete(fs.files, k)
		}
	}
	fs.mu.Unlock()
}

func parseMod(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local)
	if err != nil {
		return time.Now()
	}
	return t
}

func dirInfo(name string) os.FileInfo {
	if name == "/" || name == "" {
		name = "/"
	}
	return fileInfo{name: path.Base(name), mode: os.ModeDir | 0755, modTime: time.Now()}
}

func fileMeta(f proto.FileItem, writable bool) os.FileInfo {
	mode := os.FileMode(0444)
	if writable {
		mode = 0644
	}
	return fileInfo{name: f.Name, size: f.Size, mode: mode, modTime: parseMod(f.ModTime)}
}

// Stat 查路径。
func (fs *FS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	n, err := fs.resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	switch n.kind {
	case kindRoot:
		return dirInfo("/"), nil
	case kindShare, kindType, kindProject, kindCategory, kindScanDir:
		return dirInfo(n.name), nil
	default:
		if IsJunk(n.name) {
			return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		if !n.exists {
			return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
		}
		return fileMeta(n.file, n.share.CanUpload), nil
	}
}

// Mkdir 扫描共享或项目分类下允许建文件夹。
func (fs *FS) Mkdir(ctx context.Context, name string, _ os.FileMode) error {
	if IsJunk(path.Base(name)) {
		return nil
	}
	n, err := fs.resolve(ctx, path.Dir(name))
	if err != nil {
		return err
	}
	if !n.share.CanUpload {
		return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrPermission}
	}
	if n.kind == kindCategory {
		if err := fs.Backend.MkdirCategory(n.project.ID, n.category, n.relDir, path.Base(name)); err != nil {
			return err
		}
		fs.invalidateFiles(n.project.ID, n.category)
		return nil
	}
	if n.kind == kindProject {
		if err := fs.Backend.MkdirCategory(n.project.ID, "", "", path.Base(name)); err != nil {
			return err
		}
		fs.invalidateFiles(n.project.ID, "")
		return nil
	}
	if n.kind == kindType || (n.kind == kindShare && n.share.Kind != "scan") {
		return &os.PathError{Op: "mkdir", Path: name, Err: errUseClientNewProject}
	}
	if n.kind != kindScanDir && !(n.kind == kindShare && n.share.Kind == "scan") {
		return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrPermission}
	}
	rel := n.scanRel
	if n.kind == kindShare {
		rel = ""
	}
	if err := fs.Backend.ScanMkdir(n.share.ID, rel, path.Base(name)); err != nil {
		return err
	}
	fs.invalidateScan(n.share.ID, rel)
	return nil
}

// Rename 扫描共享或项目内允许改当前层文件或文件夹名。禁止改共享名、项目名。
func (fs *FS) Rename(ctx context.Context, oldName, newName string) error {
	if path.Dir(oldName) != path.Dir(newName) {
		return &os.PathError{Op: "rename", Path: oldName, Err: os.ErrPermission}
	}
	n, err := fs.resolve(ctx, oldName)
	if err != nil {
		return err
	}
	if !n.share.CanUpload {
		return &os.PathError{Op: "rename", Path: oldName, Err: os.ErrPermission}
	}
	if n.share.Kind == "scan" {
		rel := n.scanRel
		if err := fs.Backend.ScanRename(n.share.ID, rel, path.Base(oldName), path.Base(newName)); err != nil {
			return err
		}
		fs.invalidateScan(n.share.ID, rel)
		return nil
	}
	if n.kind != kindFile && n.kind != kindCategory {
		return &os.PathError{Op: "rename", Path: oldName, Err: os.ErrPermission}
	}
	id, err := fs.lookupDeleteID(n)
	if err != nil {
		return err
	}
	if id == "" {
		return &os.PathError{Op: "rename", Path: oldName, Err: os.ErrNotExist}
	}
	if err := fs.Backend.RenameFile(id, path.Base(newName)); err != nil {
		return err
	}
	fs.invalidateFiles(n.project.ID, "")
	return nil
}

// RemoveAll 项目共享可删根目录或分类里的文件与文件夹；扫描共享可删文件或空目录。
func (fs *FS) RemoveAll(ctx context.Context, name string) error {
	base := path.Base(name)
	if IsJunk(base) {
		return nil
	}
	n, err := fs.resolve(ctx, name)
	if err != nil {
		return err
	}
	if n.share.Kind == "scan" {
		if n.kind != kindFile && n.kind != kindScanDir {
			return &os.PathError{Op: "remove", Path: name, Err: os.ErrPermission}
		}
		if !n.share.CanDelete {
			return &os.PathError{Op: "remove", Path: name, Err: os.ErrPermission}
		}
		id := n.file.ID
		parent := n.scanRel
		if n.kind == kindScanDir {
			parent = path.Dir(n.scanRel)
			if parent == "." || parent == "/" {
				parent = ""
			}
			ents, err := fs.listScan(ctx, n.share.ID, parent)
			if err != nil {
				return err
			}
			if ent, ok := ents.byName[n.name]; ok {
				id = ent.ID
			}
		}
		if id == "" {
			return &os.PathError{Op: "remove", Path: name, Err: os.ErrNotExist}
		}
		if err := fs.Backend.ScanDelete(id); err != nil {
			return err
		}
		fs.invalidateScan(n.share.ID, parent)
		return nil
	}
	if n.kind != kindFile && n.kind != kindCategory {
		return &os.PathError{Op: "remove", Path: name, Err: os.ErrPermission}
	}
	if n.kind == kindCategory {
		if !n.share.CanDelete {
			return &os.PathError{Op: "remove", Path: name, Err: os.ErrPermission}
		}
	} else if !n.share.CanUpload && !n.share.CanDelete {
		return &os.PathError{Op: "remove", Path: name, Err: os.ErrPermission}
	}
	if n.kind == kindFile && !n.exists {
		return nil
	}
	id, err := fs.lookupDeleteID(n)
	if err != nil {
		return err
	}
	if id == "" {
		return &os.PathError{Op: "remove", Path: name, Err: os.ErrNotExist}
	}
	if err := fs.Backend.DeleteFile(id); err != nil {
		return err
	}
	if n.kind == kindCategory && n.relDir == "" {
		fs.invalidateFiles(n.project.ID, "")
	} else {
		fs.invalidateFiles(n.project.ID, n.category)
	}
	return nil
}

func (fs *FS) lookupDeleteID(n node) (string, error) {
	if n.file.ID != "" {
		return n.file.ID, nil
	}
	parentCat := n.category
	parentRel := n.relDir
	if n.kind == kindCategory {
		if n.relDir == "" {
			parentCat = ""
			parentRel = ""
		} else {
			parentRel = path.Dir(n.relDir)
			if parentRel == "." || parentRel == "/" {
				parentRel = ""
			}
		}
	}
	items, err := fs.listFiles(n.project.ID, parentCat, parentRel)
	if err != nil {
		return "", err
	}
	if ent, ok := findFile(items, n.name); ok {
		return ent.ID, nil
	}
	return "", nil
}

// OpenFile 打开目录或文件。写文件落到临时文件，关闭时再上传。
func (fs *FS) OpenFile(ctx context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	base := path.Base(name)
	creating := flag&(os.O_CREATE|os.O_WRONLY|os.O_RDWR|os.O_TRUNC) != 0

	if IsJunk(base) {
		if creating {
			return newDiscard(base), nil
		}
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}

	n, err := fs.resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	if n.kind != kindFile {
		return newDir(n.name, func() ([]os.FileInfo, error) {
			return fs.children(ctx, n)
		}), nil
	}
	if creating {
		if !n.share.CanUpload {
			return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
		}
		return fs.openWrite(ctx, n)
	}
	if !n.exists {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	if !n.share.CanDownload {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
	}
	return fs.openRead(ctx, n)
}

func (fs *FS) children(ctx context.Context, n node) ([]os.FileInfo, error) {
	switch n.kind {
	case kindRoot:
		shares, err := fs.listShares(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]os.FileInfo, 0, len(shares))
		for _, s := range shares {
			out = append(out, dirInfo(s.Name))
		}
		return out, nil
	case kindShare:
		if n.share.Kind == "scan" {
			return fs.scanChildren(ctx, n.share, "")
		}
		projs, err := fs.listProjects(n.share.ID)
		if err != nil {
			return nil, err
		}
		seenType := map[string]bool{}
		out := make([]os.FileInfo, 0, len(projs))
		for _, p := range projs {
			if p.Type == "" {
				out = append(out, dirInfo(p.Name))
				continue
			}
			if seenType[p.Type] {
				continue
			}
			seenType[p.Type] = true
			out = append(out, dirInfo(p.Type))
		}
		return out, nil
	case kindType:
		projs, err := fs.listProjects(n.share.ID)
		if err != nil {
			return nil, err
		}
		out := make([]os.FileInfo, 0)
		for _, p := range projs {
			if p.Type == n.bizType {
				out = append(out, dirInfo(p.Name))
			}
		}
		return out, nil
	case kindProject:
		items, err := fs.listFiles(n.project.ID, "", "")
		if err != nil {
			return nil, err
		}
		out := make([]os.FileInfo, 0, len(items))
		for _, f := range items {
			if IsJunk(f.Name) {
				continue
			}
			if f.IsDir {
				out = append(out, dirInfo(f.Name))
				continue
			}
			out = append(out, fileMeta(f, n.share.CanUpload))
		}
		if len(out) == 0 {
			for _, c := range n.project.Categories {
				out = append(out, dirInfo(c))
			}
		}
		return out, nil
	case kindScanDir:
		return fs.scanChildren(ctx, n.share, n.scanRel)
	case kindCategory:
		items, err := fs.listFiles(n.project.ID, n.category, n.relDir)
		if err != nil {
			return nil, err
		}
		out := make([]os.FileInfo, 0, len(items))
		for _, f := range items {
			if IsJunk(f.Name) {
				continue
			}
			if f.IsDir {
				out = append(out, dirInfo(f.Name))
				continue
			}
			out = append(out, fileMeta(f, n.share.CanUpload))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("不是目录")
	}
}

func (fs *FS) scanChildren(ctx context.Context, sh proto.Share, rel string) ([]os.FileInfo, error) {
	ents, err := fs.listScan(ctx, sh.ID, rel)
	if err != nil {
		return nil, err
	}
	out := make([]os.FileInfo, 0, len(ents.list))
	for _, e := range ents.list {
		if IsJunk(e.Name) {
			continue
		}
		if e.IsDir {
			out = append(out, dirInfo(e.Name))
			continue
		}
		out = append(out, fileMeta(proto.FileItem{
			Name: e.Name, Size: e.Size, ModTime: e.ModTime,
		}, sh.CanUpload))
	}
	return out, nil
}
