package store

import (
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// 扫描共享路径限制。
const (
	MaxScanDepth        = 16
	MaxScanList         = 5000
	maxScanMetadataList = 50000
)

// ScanEntry 扫描共享某一层里的文件或文件夹。
type ScanEntry struct {
	ID        string
	Name      string
	IsDir     bool
	Size      int64
	ModTime   string
	RelPath   string // 相对当前列出位置的子目录，不含文件名
	FileCount int    // 文件夹及下级可见文件数
}

// EncodeScanID 把扫描共享内的相对路径编成不透明句柄。
// 格式与项目文件四元组不同，避免混用。
func EncodeScanID(shareID, rel string) string {
	raw := "S\x1f" + shareID + "\x1f" + scanSlash(rel)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeScanID 解扫描句柄。不是扫描句柄时 ok=false。
func DecodeScanID(id string) (shareID, rel string, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", "", false
	}
	parts := strings.Split(string(b), "\x1f")
	if len(parts) != 3 || parts[0] != "S" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func scanSlash(rel string) string {
	return strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
}

// IsScan 此文件坐标是否属于扫描共享。
func (r *FileRef) IsScan() bool {
	return r != nil && r.Share != nil && r.Share.IsScan()
}

// CreateScanShare 绑定本机已有目录为扫描共享。不搬文件，也不在项目库下建业务目录。
func (s *Store) CreateScanShare(name, externalPath string) (*Share, error) {
	dir, err := SanitizeShareName(name)
	if err != nil {
		return nil, err
	}
	abs, err := s.validateScanRoot(externalPath)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sh := range s.cfg.Shares {
		if sh.Name == dir || sh.Dir == dir {
			return nil, ErrExists
		}
		if sh.IsScan() && samePath(sh.ExternalPath, abs) {
			return nil, fmt.Errorf("目录已被扫描共享「%s」绑定", sh.Name)
		}
	}
	sh := &Share{
		ID:           newID(),
		Name:         dir,
		Dir:          dir,
		Kind:         ShareKindScan,
		ExternalPath: abs,
		NoCreate:     true,
		Sort:         s.nextShareSortLocked(),
		CreatedAt:    now(),
	}
	s.cfg.Shares = append(s.cfg.Shares, sh)
	if err := s.save(); err != nil {
		return nil, err
	}
	s.noteCatalogScan(sh.ID)
	return sh, nil
}

// RebindScanShare 更换扫描共享绑定路径，不搬旧目录里的文件。
func (s *Store) RebindScanShare(id, externalPath string) (*Share, error) {
	abs, err := s.validateScanRoot(externalPath)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.shareByIDLocked(id)
	if err != nil {
		return nil, err
	}
	if !sh.IsScan() {
		return nil, ErrNotScan
	}
	for _, x := range s.cfg.Shares {
		if x.ID != id && x.IsScan() && samePath(x.ExternalPath, abs) {
			return nil, fmt.Errorf("目录已被扫描共享「%s」绑定", x.Name)
		}
	}
	old := sh.ExternalPath
	sh.ExternalPath = abs
	if err := s.save(); err != nil {
		sh.ExternalPath = old
		return nil, err
	}
	if samePath(old, abs) {
		s.noteCatalogScan(id)
	} else {
		s.noteCatalogScanRebind(id)
	}
	return sh, nil
}

func (s *Store) validateScanRoot(externalPath string) (string, error) {
	p := strings.TrimSpace(externalPath)
	if p == "" {
		return "", fmt.Errorf("请选择要绑定的本机目录")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", ErrScanPath
	}
	abs = filepath.Clean(abs)
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", ErrScanPath
	}
	if isFSRoot(abs) || isSensitivePath(abs) {
		return "", fmt.Errorf("不能绑定系统目录或磁盘根目录")
	}
	if pathsOverlap(abs, s.root) {
		return "", fmt.Errorf("不能绑定项目库内部，也不能把项目库指到扫描目录里")
	}
	return abs, nil
}

func isFSRoot(p string) bool {
	c := filepath.Clean(p)
	return filepath.Dir(c) == c
}

func isSensitivePath(abs string) bool {
	n := filepath.ToSlash(abs)
	if len(n) >= 2 && n[1] == ':' {
		n = n[2:]
	}
	n = strings.ToLower(strings.TrimPrefix(n, "/"))
	if n == "" {
		return true
	}
	first := strings.SplitN(n, "/", 2)[0]
	switch first {
	case "windows", "program files", "program files (x86)", "programdata",
		"$recycle.bin", "etc", "usr", "bin", "sbin", "lib", "proc", "sys", "dev", "boot":
		return true
	}
	return false
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}

func pathsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa := strings.ToLower(filepath.Clean(a))
	bb := strings.ToLower(filepath.Clean(b))
	sep := string(os.PathSeparator)
	as, bs := aa+sep, bb+sep
	return strings.HasPrefix(as, bs) || strings.HasPrefix(bs, as)
}

func splitScanRel(rel string) ([]string, error) {
	rel = scanSlash(rel)
	if rel == "" || rel == "." {
		return nil, nil
	}
	raw := strings.Split(rel, "/")
	if len(raw) > MaxScanDepth {
		return nil, fmt.Errorf("路径不能超过 %d 层", MaxScanDepth)
	}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if p == "" || p == "." {
			continue
		}
		s, err := SanitizeName(p)
		if err != nil {
			return nil, err
		}
		if s == SysDir {
			return nil, ErrReservedName
		}
		out = append(out, s)
	}
	if len(out) > MaxScanDepth {
		return nil, fmt.Errorf("路径不能超过 %d 层", MaxScanDepth)
	}
	return out, nil
}

func joinScanRel(parts []string) string {
	return strings.Join(parts, "/")
}

func (s *Store) scanJoinLocked(sh *Share, rel string) (string, []string, error) {
	if !sh.IsScan() {
		return "", nil, ErrNotScan
	}
	if strings.TrimSpace(sh.ExternalPath) == "" {
		return "", nil, ErrScanPath
	}
	parts, err := splitScanRel(rel)
	if err != nil {
		return "", nil, err
	}
	full := sh.ExternalPath
	if len(parts) > 0 {
		full = filepath.Join(append([]string{sh.ExternalPath}, parts...)...)
	}
	relBack, err := filepath.Rel(sh.ExternalPath, full)
	if err != nil || relBack == ".." || strings.HasPrefix(relBack, ".."+string(filepath.Separator)) {
		return "", nil, ErrBadName
	}
	return full, parts, nil
}

// ResolveScan 把扫描共享相对路径解析成绝对路径。最终文件可以尚不存在。
func (s *Store) ResolveScan(shareID, rel string) (string, *Share, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		return "", nil, err
	}
	full, _, err := s.scanJoinLocked(sh, rel)
	if err != nil {
		return "", nil, err
	}
	return full, sh, nil
}

func (s *Store) resolveScanFileLocked(shareID, rel string) (*FileRef, error) {
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		return nil, err
	}
	full, parts, err := s.scanJoinLocked(sh, rel)
	if err != nil {
		return nil, err
	}
	name := ""
	if len(parts) > 0 {
		name = parts[len(parts)-1]
	}
	return &FileRef{
		Share:   sh,
		Name:    name,
		Path:    full,
		ScanRel: joinScanRel(parts),
	}, nil
}

// ListScan 列出扫描共享某一层。rel 空表示根。
func (s *Store) ListScan(shareID, rel string) ([]ScanEntry, error) {
	return s.listScan(context.Background(), shareID, rel, true, true)
}

// ListScanMetadata 只列当前层，供打开目录时快速取得文件属性。
func (s *Store) ListScanMetadata(ctx context.Context, shareID, rel string) ([]ScanEntry, error) {
	return s.listScan(ctx, shareID, rel, false, false)
}

func (s *Store) listScan(ctx context.Context, shareID, rel string, countFiles, sortNames bool) ([]ScanEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	full, sh, err := s.ResolveScan(shareID, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return nil, ErrScanPath
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("「%s」不是文件夹", filepath.Base(full))
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	if len(entries) > maxScanMetadataList || (countFiles && len(entries) > MaxScanList) {
		return nil, ErrScanTooMany
	}
	baseRel := scanSlash(rel)
	out := make([]ScanEntry, 0, len(entries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Name() == SysDir || IsScanTempName(e.Name()) {
			continue
		}
		if _, err := SanitizeName(e.Name()); err != nil {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		child := e.Name()
		if baseRel != "" {
			child = baseRel + "/" + child
		}
		item := ScanEntry{
			ID:      EncodeScanID(sh.ID, child),
			Name:    e.Name(),
			IsDir:   e.IsDir(),
			Size:    fi.Size(),
			ModTime: fi.ModTime().Format(TimeFormat),
		}
		if e.IsDir() {
			item.Size = 0
			if countFiles {
				item.FileCount = countScanVisibleFiles(filepath.Join(full, e.Name()))
			}
		}
		out = append(out, item)
	}
	if !sortNames {
		return out, nil // 资源管理器按用户选择的列排序。
	}
	return sortedByName(out, func(x ScanEntry) string {
		prefix := "1/"
		if x.IsDir {
			prefix = "0/"
		}
		return prefix + x.Name
	}), nil
}

func countScanVisibleFiles(dir string) int {
	n, _ := walkScanFileCount(context.Background(), dir, func(fn fs.WalkDirFunc) error {
		return filepath.WalkDir(dir, fn)
	}, false)
	return n
}

func walkScanFileCount(ctx context.Context, root string, walk func(fs.WalkDirFunc) error, requireRoot bool) (int, error) {
	n := 0
	err := walk(func(fp string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			if requireRoot && fp == root {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if fp != root && d.Name() == SysDir {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == SysDir {
			return nil
		}
		if _, err := SanitizeName(d.Name()); err != nil {
			return nil
		}
		n++
		return nil
	})
	return n, err
}

func sortScanHits(in []ScanEntry) []ScanEntry {
	return sortedByName(in, func(x ScanEntry) string {
		kind := "1"
		if x.IsDir {
			kind = "0"
		}
		return strings.ToLower(x.RelPath) + "\x00" + kind + "/" + strings.ToLower(x.Name)
	})
}

// SearchScan 在扫描共享当前路径及以下按文件名子串搜索。q 为空时与 ListScan 相同。
func (s *Store) SearchScan(shareID, rel, q string) ([]ScanEntry, error) {
	return s.searchScan(context.Background(), shareID, rel, q, true)
}

// SearchScanMetadata 按原有顺序浏览或搜索，只返回条目属性。
func (s *Store) SearchScanMetadata(ctx context.Context, shareID, rel, q string) ([]ScanEntry, error) {
	return s.searchScan(ctx, shareID, rel, q, false)
}

func (s *Store) searchScan(ctx context.Context, shareID, rel, q string, countFiles bool) ([]ScanEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return s.listScan(ctx, shareID, rel, countFiles, true)
	}
	full, sh, err := s.ResolveScan(shareID, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return nil, ErrScanPath
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("「%s」不是文件夹", filepath.Base(full))
	}
	baseRel := scanSlash(rel)
	var out []ScanEntry
	visited := 0
	err = filepath.WalkDir(full, func(fp string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return nil
		}
		if fp == full {
			return nil
		}
		if d.Name() == SysDir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if _, e := SanitizeName(d.Name()); e != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		visited++
		if visited > maxSearchVisit {
			return filepath.SkipAll
		}
		if !nameContains(d.Name(), q) {
			return nil
		}
		walkRel, e := filepath.Rel(full, fp)
		if e != nil {
			return nil
		}
		walkRel = filepath.ToSlash(walkRel)
		parent, name := splitNamePath(walkRel)
		child := walkRel
		if baseRel != "" {
			child = baseRel + "/" + walkRel
		}
		fi, e := d.Info()
		if e != nil {
			return nil
		}
		item := ScanEntry{
			ID:      EncodeScanID(sh.ID, child),
			Name:    name,
			IsDir:   d.IsDir(),
			Size:    fi.Size(),
			ModTime: fi.ModTime().Format(TimeFormat),
			RelPath: parent,
		}
		if d.IsDir() {
			item.Size = 0
			if countFiles {
				item.FileCount = countScanVisibleFiles(fp)
			}
		}
		out = append(out, item)
		if len(out) >= MaxSearchHits {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ScanEntry{}
	}
	return sortScanHits(out), nil
}

// MkdirScan 在扫描共享当前路径下建文件夹。
func (s *Store) MkdirScan(shareID, rel, name string) error {
	name, err := SanitizeName(name)
	if err != nil {
		return err
	}
	if name == SysDir {
		return ErrReservedName
	}
	parent, _, err := s.ResolveScan(shareID, rel)
	if err != nil {
		return err
	}
	st, err := os.Stat(parent)
	if err != nil || !st.IsDir() {
		return ErrScanPath
	}
	dst := filepath.Join(parent, name)
	if fileOrDirExists(dst) {
		return ErrExists
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return err
	}
	s.noteCatalogScan(shareID)
	return nil
}

// RenameScan 改当前路径下的文件或文件夹名。
func (s *Store) RenameScan(shareID, rel, oldName, newName string) error {
	oldName, err := SanitizeName(oldName)
	if err != nil {
		return err
	}
	newName, err = SanitizeName(newName)
	if err != nil {
		return err
	}
	if oldName == SysDir || newName == SysDir {
		return ErrReservedName
	}
	if oldName == newName {
		return nil
	}
	parent, _, err := s.ResolveScan(shareID, rel)
	if err != nil {
		return err
	}
	src := filepath.Join(parent, oldName)
	dst := filepath.Join(parent, newName)
	if _, err := os.Stat(src); err != nil {
		return ErrNotFound
	}
	if fileOrDirExists(dst) {
		return ErrExists
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	s.noteCatalogScan(shareID)
	return nil
}

// RemoveScan 删除扫描共享中的文件或空文件夹。不进回收站。
func (s *Store) RemoveScan(id string) error {
	shareID, rel, ok := DecodeScanID(id)
	if !ok {
		return ErrBadFileID
	}
	full, _, err := s.ResolveScan(shareID, rel)
	if err != nil {
		return err
	}
	st, err := os.Stat(full)
	if err != nil {
		return ErrNotFound
	}
	if st.IsDir() {
		ents, err := os.ReadDir(full)
		if err != nil {
			return err
		}
		n := 0
		for _, e := range ents {
			if e.Name() == SysDir {
				continue
			}
			n++
		}
		if n > 0 {
			return ErrDirNotEmpty
		}
		if err := os.Remove(full); err != nil {
			return err
		}
		s.noteCatalogScan(shareID)
		return nil
	}
	if err := os.Remove(full); err != nil {
		return err
	}
	s.noteCatalogScan(shareID)
	return nil
}

// WalkScan 遍历扫描共享某路径下的全部文件，供打包下载。
func (s *Store) WalkScan(shareID, rel string, fn func(rel, full string, size int64) error) error {
	root, sh, err := s.ResolveScan(shareID, rel)
	if err != nil {
		return err
	}
	st, err := os.Stat(root)
	if err != nil {
		return ErrScanPath
	}
	if !st.IsDir() {
		return fn(filepath.Base(root), root, st.Size())
	}
	base := scanSlash(rel)
	return filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if info.Name() == SysDir && p != root {
				return filepath.SkipDir
			}
			relToRoot, rerr := filepath.Rel(sh.ExternalPath, p)
			if rerr == nil {
				parts := strings.Split(filepath.ToSlash(relToRoot), "/")
				if len(parts) > MaxScanDepth {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if info.Name() == SysDir {
			return nil
		}
		relToWalk, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		zipRel := filepath.ToSlash(relToWalk)
		if base != "" {
			zipRel = filepath.Base(root) + "/" + zipRel
		}
		return fn(zipRel, p, info.Size())
	})
}

// WalkScanScope 按范围遍历扫描共享。fileIDs 为空时与 WalkScan 相同；
// 有句柄时只打包这些文件或文件夹，包内路径相对打包根。
func (s *Store) WalkScanScope(shareID, rel string, fileIDs []string, fn func(rel, full string, size int64) error) error {
	ids := cleanIDs(fileIDs)
	if len(ids) == 0 {
		return s.WalkScan(shareID, rel, fn)
	}
	if len(ids) > MaxZipItems {
		return fmt.Errorf("一次最多打包 %d 项", MaxZipItems)
	}
	nodes := make([]zipNode, 0, len(ids))
	var sh *Share
	for _, id := range ids {
		ref, err := s.ResolveFile(id)
		if err != nil {
			return err
		}
		if ref.Share == nil || ref.Share.ID != shareID || !ref.IsScan() {
			return ErrBadFileID
		}
		if sh == nil {
			sh = ref.Share
		}
		st, err := os.Stat(ref.Path)
		if err != nil {
			continue
		}
		nodes = append(nodes, zipNode{
			rel: scanSlash(ref.ScanRel), full: ref.Path, dir: st.IsDir(), size: st.Size(),
		})
	}
	if sh == nil {
		return nil
	}
	return zipSelection(nodes, func(dir, prefix string, cb func(string, string, int64) error) error {
		return walkScanTree(sh, dir, prefix, cb)
	}, fn)
}

func walkScanTree(sh *Share, dir, prefix string, fn func(rel, full string, size int64) error) error {
	root := sh.ExternalPath
	return filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if info.Name() == SysDir && p != dir {
				return filepath.SkipDir
			}
			if p != dir {
				relToRoot, rerr := filepath.Rel(root, p)
				if rerr == nil {
					parts := strings.Split(filepath.ToSlash(relToRoot), "/")
					if len(parts) > MaxScanDepth {
						return filepath.SkipDir
					}
				}
			}
			return nil
		}
		if info.Name() == SysDir {
			return nil
		}
		relToWalk, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		zipRel := joinZip(prefix, filepath.ToSlash(relToWalk))
		if zipRel == "" || strings.Contains(zipRel, "..") {
			return nil
		}
		return fn(zipRel, p, info.Size())
	})
}

func parentScanRel(rel string) string {
	rel = scanSlash(rel)
	if rel == "" {
		return ""
	}
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return ""
	}
	return rel[:i]
}

func joinRelName(rel, name string) string {
	rel = scanSlash(rel)
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

// copyAssembledTo 把隔离区合并文件落到扫描目录，跨盘时复制。
func copyAssembledTo(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}
