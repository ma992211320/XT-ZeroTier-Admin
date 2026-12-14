package store

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MaxSearchHits 一次按名搜索最多返回条数。
const MaxSearchHits = 2000

const maxSearchVisit = 30000

// FileInfo 项目分类下某一层的文件或文件夹。
type FileInfo struct {
	ID        string
	Name      string
	Size      int64
	ModTime   string
	Versions  int
	IsDir     bool
	RelPath   string // 相对当前列出位置的子目录，不含文件名；当前层为空
	FileCount int    // 文件夹及下级可见文件数，不含旁路与子文件夹本身
}

// FileRef 解析后的文件坐标。
type FileRef struct {
	Share    *Share
	Project  *Project
	Category string
	RelDir   string // 分类内相对目录，根层为空
	Name     string
	Path     string // 磁盘绝对路径
	ScanRel  string // 扫描共享内相对路径，项目文件为空
}

// ErrBadFileID 文件句柄非法或已失效。
var ErrBadFileID = errors.New("文件句柄无效")

// EncodeFileID 把分类根下的文件编成不透明句柄（四段，旧客户端可解析）。
func EncodeFileID(shareID, projectID, category, name string) string {
	raw := strings.Join([]string{shareID, projectID, category, name}, "\x1f")
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// EncodeFileIDAt 把分类内相对目录下的文件编成句柄。relDir 为空时与 EncodeFileID 相同。
func EncodeFileIDAt(shareID, projectID, category, relDir, name string) string {
	rel, err := NormRel(relDir)
	if err != nil || rel == "" {
		return EncodeFileID(shareID, projectID, category, name)
	}
	raw := strings.Join([]string{shareID, projectID, category, rel, name}, "\x1f")
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeFileID 解出坐标。四段为分类根文件（relDir 空）；五段含子目录。
func DecodeFileID(id string) (shareID, projectID, category, relDir, name string, err error) {
	b, e := base64.RawURLEncoding.DecodeString(id)
	if e != nil {
		return "", "", "", "", "", ErrBadFileID
	}
	parts := strings.Split(string(b), "\x1f")
	switch len(parts) {
	case 4:
		return parts[0], parts[1], parts[2], "", parts[3], nil
	case 5:
		return parts[0], parts[1], parts[2], parts[3], parts[4], nil
	default:
		return "", "", "", "", "", ErrBadFileID
	}
}

// ResolveFile 把句柄还原成磁盘路径，逐段重新校验。
// 句柄是客户端传来的，必须当作不可信输入处理。
func (s *Store) ResolveFile(id string) (*FileRef, error) {
	if shareID, rel, ok := DecodeScanID(id); ok {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.resolveScanFileLocked(shareID, rel)
	}
	shareID, projectID, category, relDir, name, err := DecodeFileID(id)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		return nil, err
	}
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		return nil, err
	}
	if p.ShareID != sh.ID {
		return nil, ErrBadFileID
	}
	if strings.TrimSpace(category) != "" {
		c, err := SanitizeName(category)
		if err != nil {
			return nil, ErrBadFileID
		}
		category = c
		if !containsString(p.Categories, category) {
			dir := s.projectAbs(sh, p, category)
			if st, e := os.Stat(dir); e != nil || !st.IsDir() {
				return nil, ErrBadFileID
			}
		}
	} else {
		category = ""
	}
	rel, err := NormRel(relDir)
	if err != nil {
		return nil, err
	}
	full, err := s.fileDiskPath(sh, p, category, rel, name)
	if err != nil {
		return nil, err
	}
	return &FileRef{Share: sh, Project: p, Category: category, RelDir: rel, Name: name, Path: full}, nil
}

func (s *Store) fileDiskPath(sh *Share, p *Project, category, relDir, name string) (string, error) {
	parts := append([]string{sh.Dir}, projectRelParts(p)...)
	if strings.TrimSpace(category) != "" {
		c, err := SanitizeName(category)
		if err != nil {
			return "", err
		}
		parts = append(parts, c)
	}
	segs, err := SplitRel(relDir)
	if err != nil {
		return "", err
	}
	parts = append(parts, segs...)
	if name != "" && name != "." {
		n, err := SanitizeName(name)
		if err != nil {
			return "", err
		}
		parts = append(parts, n)
	}
	return SafeJoin(s.root, parts...)
}

// ListFiles 列出项目某分类根下的一层（文件 + 文件夹）。
func (s *Store) ListFiles(projectID, category string) ([]FileInfo, error) {
	return s.ListDir(projectID, category, "")
}

// ListDir 列出项目某分类相对目录下的一层（文件 + 文件夹，不递归）。
func (s *Store) ListDir(projectID, category, relDir string) ([]FileInfo, error) {
	s.mu.RLock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	s.mu.RUnlock()

	rel, err := NormRel(relDir)
	if err != nil {
		return nil, err
	}
	dir, err := s.CategoryRelPath(sh, p, category, rel)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []FileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}

	verCat := category
	if verCat == "" {
		verCat = RootVersionDir
	}
	verParts := append([]string{VersionsDir, sh.Dir}, projectRelParts(p)...)
	verParts = append(verParts, verCat)
	if segs, e := SplitRel(rel); e == nil {
		verParts = append(verParts, segs...)
	}
	verDir := s.SysPath(verParts...)
	out := make([]FileInfo, 0, len(entries))
	atProjectRoot := category == "" && rel == ""
	for _, e := range entries {
		if e.Name() == SysDir || e.Name() == RootVersionDir {
			continue
		}
		if atProjectRoot && e.Name() == ActivityLogName {
			continue
		}
		if !e.IsDir() && hiddenSidecarInDir(dir, e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if e.IsDir() {
			childDir := filepath.Join(dir, e.Name())
			info := FileInfo{
				Name:      e.Name(),
				ModTime:   fi.ModTime().Format(TimeFormat),
				IsDir:     true,
				FileCount: countVisibleFiles(childDir, false),
			}
			if atProjectRoot {
				info.ID = EncodeFileIDAt(sh.ID, p.ID, e.Name(), "", ".")
			} else {
				child, err := NormRel(joinWhere(rel, e.Name()))
				if err != nil {
					continue
				}
				info.ID = EncodeFileIDAt(sh.ID, p.ID, category, child, ".")
			}
			out = append(out, info)
			continue
		}
		out = append(out, FileInfo{
			ID:       EncodeFileIDAt(sh.ID, p.ID, category, rel, e.Name()),
			Name:     e.Name(),
			Size:     fi.Size(),
			ModTime:  fi.ModTime().Format(TimeFormat),
			Versions: countVersions(verDir, e.Name()),
		})
	}
	return sortDirEntries(out), nil
}

func countVisibleFiles(dir string, hideActivity bool) int {
	_ = hideActivity
	n := 0
	_ = filepath.WalkDir(dir, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if fp == dir {
				return nil
			}
			if name == SysDir || name == RootVersionDir {
				return filepath.SkipDir
			}
			return nil
		}
		if name == SysDir || name == RootVersionDir {
			return nil
		}
		if name == ActivityLogName {
			return nil
		}
		if hiddenSidecarInDir(filepath.Dir(fp), name) {
			return nil
		}
		n++
		return nil
	})
	return n
}

func sortDirEntries(in []FileInfo) []FileInfo {
	return sortedByName(in, func(x FileInfo) string {
		if x.IsDir {
			return "0/" + strings.ToLower(x.Name)
		}
		return "1/" + strings.ToLower(x.Name)
	})
}

func sortSearchHits(in []FileInfo) []FileInfo {
	return sortedByName(in, func(x FileInfo) string {
		kind := "1"
		if x.IsDir {
			kind = "0"
		}
		return strings.ToLower(x.RelPath) + "\x00" + kind + "/" + strings.ToLower(x.Name)
	})
}

func (s *Store) fileVersionCount(sh *Share, p *Project, category, relDir, name string) int {
	verCat := category
	if verCat == "" {
		verCat = RootVersionDir
	}
	parts := append([]string{VersionsDir, sh.Dir}, projectRelParts(p)...)
	parts = append(parts, verCat)
	if segs, e := SplitRel(relDir); e == nil {
		parts = append(parts, segs...)
	}
	return countVersions(s.SysPath(parts...), name)
}

func searchFileInfo(sh *Share, p *Project, listCat, listRel, walkRel string, isDir bool, size int64, modTime string) (FileInfo, bool) {
	parent, name := splitNamePath(walkRel)
	if name == "" {
		return FileInfo{}, false
	}
	fileCat, fileRel, fileName := searchFileCoords(listCat, listRel, walkRel, isDir)
	var id string
	if isDir {
		id = EncodeFileIDAt(sh.ID, p.ID, fileCat, fileRel, ".")
	} else {
		id = EncodeFileIDAt(sh.ID, p.ID, fileCat, fileRel, fileName)
	}
	return FileInfo{
		ID: id, Name: name, Size: size, ModTime: modTime, IsDir: isDir, RelPath: parent,
	}, true
}

func searchFileCoords(listCat, listRel, walkRel string, isDir bool) (category, relDir, name string) {
	parent, name := splitNamePath(walkRel)
	if strings.TrimSpace(listCat) == "" {
		segs := strings.Split(walkRel, "/")
		if len(segs) == 1 {
			if isDir {
				return name, "", "."
			}
			return "", "", name
		}
		if isDir {
			return segs[0], strings.Join(segs[1:], "/"), "."
		}
		return segs[0], strings.Join(segs[1:len(segs)-1], "/"), segs[len(segs)-1]
	}
	if isDir {
		return listCat, joinWhere(listRel, walkRel), "."
	}
	return listCat, joinWhere(listRel, parent), name
}

// SearchDir 在当前层及以下按文件名子串搜索。q 为空时与 ListDir 相同，不递归。
func (s *Store) SearchDir(projectID, category, relDir, q string) ([]FileInfo, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return s.ListDir(projectID, category, relDir)
	}
	s.mu.RLock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	s.mu.RUnlock()

	rel, err := NormRel(relDir)
	if err != nil {
		return nil, err
	}
	dir, err := s.CategoryRelPath(sh, p, category, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []FileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return []FileInfo{}, nil
	}

	var out []FileInfo
	visited := 0
	err = filepath.WalkDir(dir, func(fp string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if fp == dir {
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
		visited++
		if visited > maxSearchVisit {
			return filepath.SkipAll
		}
		walkRel, e := filepath.Rel(dir, fp)
		if e != nil {
			return nil
		}
		walkRel = filepath.ToSlash(walkRel)
		parent, _ := splitNamePath(walkRel)
		if category == "" && rel == "" && parent == "" && name == ActivityLogName {
			return nil
		}
		if !d.IsDir() && hiddenSidecarInDir(filepath.Dir(fp), name) {
			return nil
		}
		if !nameContains(name, q) {
			return nil
		}
		fi, e := d.Info()
		if e != nil {
			return nil
		}
		item, ok := searchFileInfo(sh, p, category, rel, walkRel, d.IsDir(), fi.Size(), fi.ModTime().Format(TimeFormat))
		if !ok {
			return nil
		}
		if d.IsDir() {
			item.Size = 0
			item.FileCount = countVisibleFiles(fp, false)
		} else {
			fileCat, fileRel, fileName := searchFileCoords(category, rel, walkRel, false)
			item.Versions = s.fileVersionCount(sh, p, fileCat, fileRel, fileName)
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
		out = []FileInfo{}
	}
	return sortSearchHits(out), nil
}

// MkdirCategory 在项目分类的相对目录下建文件夹。已存在返回 ErrExists。
func (s *Store) MkdirCategory(projectID, category, relDir, name string) error {
	name, err := SanitizeName(name)
	if err != nil {
		return err
	}
	if name == SysDir || name == RootVersionDir || name == ActivityLogName {
		return ErrReservedName
	}
	s.mu.RLock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		s.mu.RUnlock()
		return err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	if sh.IsScan() {
		return ErrScanShare
	}
	if strings.TrimSpace(category) == "" && strings.TrimSpace(relDir) == "" {
		return s.AddCategory(projectID, name)
	}
	parent, err := s.CategoryRelPath(sh, p, category, relDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(parent, name)
	if fileOrDirExists(dst) {
		return ErrExists
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return err
	}
	s.noteCatalogProject(projectID)
	return nil
}

// DeleteFile 删文件：移进回收站，不真删。deviceID 记下是谁删的，用户端只给本人看。
func (s *Store) DeleteFile(fileID, by, deviceID string) error {
	ref, err := s.ResolveFile(fileID)
	if err != nil {
		return err
	}
	if ref.IsScan() {
		return ErrScanShare
	}
	if IsActivityLog(ref.Category, ref.RelDir, ref.Name) {
		return ErrReservedName
	}
	if hiddenSidecarInDir(filepath.Dir(ref.Path), ref.Name) {
		return ErrReservedName
	}
	if _, err := os.Stat(ref.Path); err != nil {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	recycleName := ref.Name
	if recycleName == "." {
		if ref.RelDir != "" {
			recycleName = filepath.Base(filepath.FromSlash(ref.RelDir))
		} else if ref.Category != "" {
			recycleName = ref.Category
		}
	}
	where := fileRecycleWhere(ref.Share, ref.Project, ref.Category, ref.RelDir)
	if recycleName != "." && ref.Name == "." && ref.RelDir == "" {
		where = projectRecycleWhere(ref.Share, ref.Project)
	}
	if ref.Name != "." {
		s.recycleSidecarsLocked(filepath.Dir(ref.Path), ref.Name, where, by, deviceID)
	}
	if err := s.moveToRecycleLocked(ref.Path, where, recycleName, by, deviceID); err != nil {
		return err
	}
	if ref.Category != "" && ref.RelDir == "" && ref.Name == "." {
		p, err := s.projectByIDLocked(ref.Project.ID)
		if err != nil {
			return err
		}
		p.Categories = removeString(p.Categories, ref.Category)
		if err := s.save(); err != nil {
			return err
		}
		s.noteCatalogProject(ref.Project.ID)
		return nil
	}
	s.noteCatalogProject(ref.Project.ID)
	return nil
}

// RenameEntry 改项目内文件或文件夹名。历史版本目录跟着走。
// 根层分类文件夹还会改项目 Categories。
func (s *Store) RenameEntry(fileID, newName string) error {
	name, err := SanitizeName(newName)
	if err != nil {
		return err
	}
	if name == SysDir || name == RootVersionDir || name == ActivityLogName {
		return ErrReservedName
	}
	ref, err := s.ResolveFile(fileID)
	if err != nil {
		return err
	}
	if ref.IsScan() {
		return ErrScanShare
	}
	if IsActivityLog(ref.Category, ref.RelDir, ref.Name) {
		return ErrReservedName
	}
	if hiddenSidecarInDir(filepath.Dir(ref.Path), ref.Name) {
		return ErrReservedName
	}
	st, err := os.Stat(ref.Path)
	if err != nil {
		return ErrNotFound
	}
	oldName := entryDisplayName(ref)
	if oldName == name {
		return nil
	}
	if !st.IsDir() && IsActivityLog(ref.Category, ref.RelDir, name) {
		return ErrReservedName
	}
	parent := filepath.Dir(ref.Path)
	dst := filepath.Join(parent, name)
	if fileOrDirExists(dst) {
		return ErrExists
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasActiveUploads("", ref.Project.ID) {
		return ErrUploading
	}
	if err := os.Rename(ref.Path, dst); err != nil {
		return err
	}
	if !st.IsDir() {
		if err := s.renameSidecars(parent, oldName, name); err != nil {
			_ = os.Rename(dst, ref.Path)
			return err
		}
	}

	srcVer := s.versionDirFor(ref.Share, ref.Project, ref.Category, ref.RelDir, ref.Name)
	dstCat, dstRel, dstFile := ref.Category, ref.RelDir, name
	if st.IsDir() {
		dstFile = "."
		if ref.RelDir == "" {
			dstCat = name
			dstRel = ""
		} else {
			dstRel = joinWhere(parentRelDir(ref.RelDir), name)
		}
		srcVer = s.versionDirFor(ref.Share, ref.Project, ref.Category, ref.RelDir, ".")
	}
	dstVer := s.versionDirFor(ref.Share, ref.Project, dstCat, dstRel, dstFile)
	if err := s.relocateVersionTree(srcVer, dstVer); err != nil {
		_ = os.Rename(dst, ref.Path)
		return err
	}
	if st.IsDir() && ref.RelDir == "" && ref.Category != "" {
		p, err := s.projectByIDLocked(ref.Project.ID)
		if err != nil {
			return err
		}
		p.Categories = replaceString(p.Categories, ref.Category, name)
		if err := s.save(); err != nil {
			return err
		}
		s.noteCatalogProject(ref.Project.ID)
		return nil
	}
	s.noteCatalogProject(ref.Project.ID)
	return nil
}

func entryDisplayName(ref *FileRef) string {
	if ref.Name != "" && ref.Name != "." {
		return ref.Name
	}
	if ref.RelDir != "" {
		return filepath.Base(filepath.FromSlash(ref.RelDir))
	}
	return ref.Category
}

func parentRelDir(rel string) string {
	segs, err := SplitRel(rel)
	if err != nil || len(segs) <= 1 {
		return ""
	}
	return strings.Join(segs[:len(segs)-1], "/")
}

// MoveFile 把项目文件挪到同一项目的另一个分类。历史版本跟着走。
// 目标已有同名且 overwrite=false 时返回 ErrExists；overwrite=true 时目标当前文件进版本库。
func (s *Store) MoveFile(fileID, destCategory string, overwrite bool) error {
	ref, err := s.ResolveFile(fileID)
	if err != nil {
		return err
	}
	if ref.IsScan() {
		return ErrScanShare
	}
	if ref.Name == "." {
		return fmt.Errorf("请先进入文件夹再移动其中的文件")
	}
	if IsActivityLog(ref.Category, ref.RelDir, ref.Name) {
		return ErrReservedName
	}
	if hiddenSidecarInDir(filepath.Dir(ref.Path), ref.Name) {
		return ErrReservedName
	}
	dest, err := SanitizeName(destCategory)
	if err != nil {
		return err
	}
	if dest == ref.Category {
		if dest == "" {
			return fmt.Errorf("已经在项目根目录")
		}
		return fmt.Errorf("已经在「%s」", dest)
	}
	if dest != "" && !containsString(ref.Project.Categories, dest) {
		dir := filepath.Join(s.root, ref.Share.Dir, ref.Project.Dir, dest)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("项目没有分类「%s」", dest)
		}
	}
	if _, err := os.Stat(ref.Path); err != nil {
		return ErrNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasActiveUploads("", ref.Project.ID) {
		return ErrUploading
	}
	dstDir, err := s.CategoryRelPath(ref.Share, ref.Project, dest, ref.RelDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	dstPath := filepath.Join(dstDir, ref.Name)
	keep := ref.Share.KeepVer
	if fileExists(dstPath) {
		if !overwrite {
			return ErrExists
		}
		dstRef := &FileRef{
			Share: ref.Share, Project: ref.Project,
			Category: dest, RelDir: ref.RelDir, Name: ref.Name, Path: dstPath,
		}
		if _, err := s.overwritePrepare(dstRef, keep); err != nil {
			return err
		}
	}
	srcDir := filepath.Dir(ref.Path)
	if err := os.Rename(ref.Path, dstPath); err != nil {
		return err
	}
	s.relocateSidecars(srcDir, dstDir, ref.Name, keep)
	if err := s.relocateVersions(ref.Share, ref.Project, ref.Category, dest, ref.RelDir, ref.Name); err != nil {
		return err
	}
	if ref.Project != nil {
		s.noteCatalogProject(ref.Project.ID)
	}
	return nil
}

// StatFile 返回文件大小等信息，供下载前校验。
func (s *Store) StatFile(fileID string) (*FileRef, os.FileInfo, error) {
	ref, err := s.ResolveFile(fileID)
	if err != nil {
		return nil, nil, err
	}
	if s.hiddenFromUsers(ref) {
		return nil, nil, ErrNotFound
	}
	fi, err := os.Stat(ref.Path)
	if err != nil {
		return nil, nil, ErrNotFound
	}
	if fi.IsDir() {
		return nil, nil, ErrBadFileID
	}
	return ref, fi, nil
}

// WalkProject 遍历项目下所有分类的文件，供打包下载使用。
// 回调收到的 rel 是 zip 内的相对路径（分类/文件名）。
func (s *Store) WalkProject(projectID string, categories []string, fn func(rel, full string, size int64) error) error {
	s.mu.RLock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		s.mu.RUnlock()
		return err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	s.mu.RUnlock()
	if err != nil {
		return err
	}

	want := categories
	if len(want) == 0 {
		base := s.projectAbs(sh, p)
		if entries, err := os.ReadDir(base); err == nil {
			for _, e := range entries {
				if e.IsDir() || e.Name() == SysDir || e.Name() == ActivityLogName {
					continue
				}
				if hiddenSidecarInDir(base, e.Name()) {
					continue
				}
				fp := filepath.Join(base, e.Name())
				fi, err := e.Info()
				if err != nil {
					continue
				}
				if err := fn(e.Name(), fp, fi.Size()); err != nil {
					return err
				}
			}
		}
		want = p.Categories
	}
	for _, c := range want {
		dir := s.projectAbs(sh, p, c)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(fp string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == SysDir {
					return filepath.SkipDir
				}
				return nil
			}
			if hiddenSidecarInDir(filepath.Dir(fp), d.Name()) {
				return nil
			}
			rel, err := filepath.Rel(dir, fp)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			return fn(c+"/"+rel, fp, fi.Size())
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// MaxZipItems 一次按句柄打包最多接受的项数。
const MaxZipItems = 2000

// WalkProjectScope 按范围遍历项目文件，供打包下载。
// 有 fileIDs 时只打包这些文件或文件夹；否则 path 非空时只打包该目录（"." 表示分类根），
// 包内路径相对该目录。两者都没有时与 WalkProject 相同，供旧客户端使用。
func (s *Store) WalkProjectScope(projectID, category, path string, fileIDs []string, fn func(rel, full string, size int64) error) error {
	ids := cleanIDs(fileIDs)
	if len(ids) > 0 {
		if len(ids) > MaxZipItems {
			return fmt.Errorf("一次最多打包 %d 项", MaxZipItems)
		}
		return s.walkProjectSelection(projectID, ids, fn)
	}
	path = strings.TrimSpace(path)
	if path != "" {
		if path == "." {
			if strings.TrimSpace(category) == "" {
				return s.WalkProject(projectID, nil, fn)
			}
			path = ""
		}
		return s.walkProjectTree(projectID, category, path, fn)
	}
	var cats []string
	if c := strings.TrimSpace(category); c != "" {
		cats = []string{c}
	}
	return s.WalkProject(projectID, cats, fn)
}

func (s *Store) walkProjectTree(projectID, category, rel string, fn func(rel, full string, size int64) error) error {
	dir, err := s.scopeDir(projectID, category, rel)
	if err != nil {
		return err
	}
	return walkVisibleFiles(dir, "", fn)
}

func (s *Store) scopeDir(projectID, category, rel string) (string, error) {
	rel, err := NormRel(rel)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		return "", err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		return "", err
	}
	category = strings.TrimSpace(category)
	if category != "" {
		c, err := SanitizeName(category)
		if err != nil {
			return "", ErrBadFileID
		}
		category = c
	}
	dir, err := s.fileDiskPath(sh, p, category, rel, ".")
	if err != nil {
		return "", err
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", ErrNotFound
	}
	return dir, nil
}

func (s *Store) walkProjectSelection(projectID string, ids []string, fn func(rel, full string, size int64) error) error {
	nodes := make([]zipNode, 0, len(ids))
	for _, id := range ids {
		ref, err := s.ResolveFile(id)
		if err != nil {
			return err
		}
		if ref.Project == nil || ref.Project.ID != projectID || ref.IsScan() {
			return ErrBadFileID
		}
		if s.hiddenFromUsers(ref) {
			continue
		}
		st, err := os.Stat(ref.Path)
		if err != nil {
			continue
		}
		nodes = append(nodes, zipNode{
			rel: projectTreeRel(ref), full: ref.Path, dir: st.IsDir(), size: st.Size(),
		})
	}
	return zipSelection(nodes, func(dir, prefix string, cb func(string, string, int64) error) error {
		return walkVisibleFiles(dir, prefix, cb)
	}, fn)
}

func projectTreeRel(ref *FileRef) string {
	parts := make([]string, 0, 3)
	if ref.Category != "" {
		parts = append(parts, ref.Category)
	}
	if ref.RelDir != "" {
		parts = append(parts, ref.RelDir)
	}
	if ref.Name != "" && ref.Name != "." {
		parts = append(parts, ref.Name)
	}
	return strings.Join(parts, "/")
}

type zipNode struct {
	rel  string
	full string
	dir  bool
	size int64
}

func zipSelection(nodes []zipNode, walkDir func(dir, prefix string, fn func(string, string, int64) error) error, fn func(string, string, int64) error) error {
	if len(nodes) == 0 {
		return nil
	}
	if len(nodes) == 1 && nodes[0].dir {
		return walkDir(nodes[0].full, "", fn)
	}
	if len(nodes) == 1 && !nodes[0].dir {
		return fn(zipBase(nodes[0].rel, nodes[0].full), nodes[0].full, nodes[0].size)
	}
	rels := make([]string, len(nodes))
	for i, n := range nodes {
		rels[i] = n.rel
	}
	base := commonParent(rels)
	seen := map[string]bool{}
	for _, n := range nodes {
		if n.dir {
			prefix := relUnder(base, n.rel)
			err := walkDir(n.full, prefix, func(rel, full string, size int64) error {
				if seen[full] {
					return nil
				}
				seen[full] = true
				return fn(rel, full, size)
			})
			if err != nil {
				return err
			}
			continue
		}
		if seen[n.full] {
			continue
		}
		seen[n.full] = true
		name := relUnder(base, n.rel)
		if name == "" {
			name = zipBase(n.rel, n.full)
		}
		if err := fn(name, n.full, n.size); err != nil {
			return err
		}
	}
	return nil
}

func zipBase(rel, full string) string {
	rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		rel = rel[i+1:]
	}
	if rel != "" && rel != "." {
		return rel
	}
	return filepath.Base(full)
}

func commonParent(rels []string) string {
	parents := make([]string, len(rels))
	for i, r := range rels {
		parents[i] = parentRel(r)
	}
	return commonPrefixDir(parents)
}

func parentRel(r string) string {
	r = strings.Trim(strings.ReplaceAll(r, "\\", "/"), "/")
	i := strings.LastIndex(r, "/")
	if i < 0 {
		return ""
	}
	return r[:i]
}

func commonPrefixDir(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	parts := splitSlash(dirs[0])
	for _, d := range dirs[1:] {
		segs := splitSlash(d)
		n := 0
		for n < len(parts) && n < len(segs) && parts[n] == segs[n] {
			n++
		}
		parts = parts[:n]
	}
	return strings.Join(parts, "/")
}

func splitSlash(d string) []string {
	d = strings.Trim(d, "/")
	if d == "" {
		return nil
	}
	return strings.Split(d, "/")
}

func relUnder(base, full string) string {
	full = strings.Trim(strings.ReplaceAll(full, "\\", "/"), "/")
	base = strings.Trim(strings.ReplaceAll(base, "\\", "/"), "/")
	if base == "" {
		return full
	}
	if full == base {
		return ""
	}
	if strings.HasPrefix(full, base+"/") {
		return strings.TrimPrefix(full, base+"/")
	}
	return full
}

func joinZip(prefix, rel string) string {
	rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
	prefix = strings.Trim(strings.ReplaceAll(prefix, "\\", "/"), "/")
	if rel == "" || rel == "." {
		return prefix
	}
	if prefix == "" {
		return rel
	}
	return prefix + "/" + rel
}

func cleanIDs(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func walkVisibleFiles(dir, prefix string, fn func(rel, full string, size int64) error) error {
	return filepath.WalkDir(dir, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if fp != dir && (d.Name() == SysDir || d.Name() == RootVersionDir) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == SysDir || d.Name() == RootVersionDir {
			return nil
		}
		if hiddenSidecarInDir(filepath.Dir(fp), d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, fp)
		if err != nil {
			return nil
		}
		rel = joinZip(prefix, filepath.ToSlash(rel))
		if rel == "" || strings.Contains(rel, "..") {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		return fn(rel, fp, fi.Size())
	})
}
