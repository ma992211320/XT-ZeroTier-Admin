package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProjectPath 项目在磁盘上的目录。有业务类型时在共享和项目之间多一层。
func (s *Store) ProjectPath(sh *Share, p *Project) string {
	return s.projectAbs(sh, p)
}

// CategoryPath 项目某个分类的目录。空分类表示项目根。分类名会重新校验。
func (s *Store) CategoryPath(sh *Share, p *Project, category string) (string, error) {
	if strings.TrimSpace(category) == "" {
		return s.ProjectPath(sh, p), nil
	}
	c, err := SanitizeName(category)
	if err != nil {
		return "", err
	}
	dir := s.projectAbs(sh, p, c)
	if containsString(p.Categories, c) {
		return dir, nil
	}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir, nil
	}
	return "", fmt.Errorf("项目「%s」没有「%s」这个分类", p.Name, c)
}

// CategoryRelPath 分类下某一层相对目录的磁盘路径。relDir 为空即分类根。
func (s *Store) CategoryRelPath(sh *Share, p *Project, category, relDir string) (string, error) {
	base, err := s.CategoryPath(sh, p, category)
	if err != nil {
		return "", err
	}
	segs, err := SplitRel(relDir)
	if err != nil {
		return "", err
	}
	if len(segs) == 0 {
		return base, nil
	}
	return filepath.Join(append([]string{base}, segs...)...), nil
}

// ListProjects 列出某共享下的项目（按名称排序）。
func (s *Store) ListProjects(shareID string) []*Project {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Project
	for _, p := range s.cfg.Projects {
		if p.ShareID == shareID {
			out = append(out, p)
		}
	}
	return sortedByName(out, func(x *Project) string { return x.Name })
}

// ProjectByID 按 ID 取项目。
func (s *Store) ProjectByID(id string) (*Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.projectByIDLocked(id)
}

func (s *Store) projectByIDLocked(id string) (*Project, error) {
	for _, p := range s.cfg.Projects {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, ErrNotFound
}

// CreateProject 新建项目：按勾选的分类建好子目录。
// 勾选范围必须是该共享分类模板的子集，空则用模板全集。
func (s *Store) CreateProject(shareID, name string, categories []string, createdBy string) (*Project, error) {
	return s.CreateProjectOwned(shareID, name, categories, createdBy, "", "")
}

// CreateProjectOwned 新建项目并记下创建设备 ID，供用户端判断谁能改名。
// typ 为空时建成未分类（目录直接在共享下）。共享设了类型时，HTTP 接口会拒绝空类型。
func (s *Store) CreateProjectOwned(shareID, name string, categories []string, createdBy, createdByID, typ string) (*Project, error) {
	dir, err := SanitizeName(name)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createProjectLocked(newID(), shareID, dir, categories, createdBy, createdByID, typ)
}

// CreateProjectFromCloud 储存端离线时用户在云端新建的项目，按云端给的 ID 在本地建出来（离线上传都认这个 ID）。
// 这个 ID 已经建过（回执丢了重来）直接返回它；本地已有同名项目时返回那个项目且 existing=true，由调用方让云端改投。
func (s *Store) CreateProjectFromCloud(id, shareID, name string, categories []string, createdBy, createdByID, typ string) (p *Project, existing bool, err error) {
	if len(id) != 16 || strings.Trim(strings.ToLower(id), "0123456789abcdef") != "" {
		return nil, false, fmt.Errorf("项目 ID 无效")
	}
	dir, err := SanitizeName(name)
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, err := s.projectByIDLocked(id); err == nil {
		return p, false, nil
	}
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		return nil, false, err
	}
	if !sh.IsScan() {
		if t, err := s.normalizeTypeLocked(sh, typ); err == nil {
			rel := projectDirOf(t, dir)
			for _, p := range s.cfg.Projects {
				if p.ShareID == shareID && strings.EqualFold(p.Dir, rel) {
					return p, true, nil
				}
			}
		}
	}
	p, err = s.createProjectLocked(id, shareID, dir, categories, createdBy, createdByID, typ)
	return p, false, err
}

func (s *Store) createProjectLocked(id, shareID, dir string, categories []string, createdBy, createdByID, typ string) (*Project, error) {
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		return nil, err
	}
	if sh.IsScan() {
		return nil, ErrScanShare
	}
	typ, err = s.normalizeTypeLocked(sh, typ)
	if err != nil {
		return nil, err
	}
	rel := projectDirOf(typ, dir)
	for _, p := range s.cfg.Projects {
		if p.ShareID == shareID && p.Dir == rel {
			return nil, ErrExists
		}
	}

	cats := dedupStrings(categories)
	if len(cats) == 0 {
		cats = append([]string(nil), sh.Categories...)
	} else {
		for _, c := range cats {
			if !containsString(sh.Categories, c) {
				return nil, fmt.Errorf("分类「%s」不在共享「%s」的模板里", c, sh.Name)
			}
		}
	}

	base := s.projectAbsDir(sh.Dir, rel)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, fmt.Errorf("建项目目录失败: %w", err)
	}
	for _, c := range cats {
		if err := os.MkdirAll(filepath.Join(base, c), 0o755); err != nil {
			return nil, fmt.Errorf("建分类目录失败: %w", err)
		}
	}

	p := &Project{
		ID:          id,
		ShareID:     shareID,
		Name:        dir,
		Dir:         rel,
		Type:        typ,
		Categories:  cats,
		CreatedBy:   createdBy,
		CreatedByID: strings.TrimSpace(createdByID),
		CreatedAt:   now(),
	}
	s.cfg.Projects = append(s.cfg.Projects, p)
	if err := s.save(); err != nil {
		return nil, err
	}
	s.initActivityLogLocked(sh, p)
	s.noteCatalogProject(p.ID)
	return p, nil
}

// AddCategory 给已有项目补一个分类文件夹。名称只过 SanitizeName，不要求在共享模板里。
func (s *Store) AddCategory(projectID, category string) error {
	c, err := SanitizeName(category)
	if err != nil {
		return err
	}
	if c == RootVersionDir || c == ActivityLogName {
		return ErrReservedName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		return err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		return err
	}
	if sh.IsScan() {
		return ErrScanShare
	}
	return s.addProjectFolderLocked(sh, p, c)
}

func (s *Store) addProjectFolderLocked(sh *Share, p *Project, c string) error {
	dst := s.projectAbs(sh, p, c)
	if st, err := os.Stat(dst); err == nil && !st.IsDir() {
		return fmt.Errorf("已有同名文件「%s」", c)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	if containsString(p.Categories, c) {
		s.noteCatalogProject(p.ID)
		return nil
	}
	p.Categories = append(p.Categories, c)
	if err := s.save(); err != nil {
		return err
	}
	s.noteCatalogProject(p.ID)
	return nil
}

// DeleteProject 删项目：整个目录移进回收站，元数据摘除。
// 不做真删，30 天内还能捞回来。deviceID 记下是谁删的。
func (s *Store) DeleteProject(projectID, by, deviceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, p := range s.cfg.Projects {
		if p.ID == projectID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	p := s.cfg.Projects[idx]
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		return err
	}
	src := s.projectAbs(sh, p)
	recycleID := ""
	if _, err := os.Stat(src); err == nil {
		if recycleID, err = s.recycleLocked(src, projectRecycleWhere(sh, p), p.Name, by, deviceID, p.Type); err != nil {
			return err
		}
	}
	s.moveTasksToRecycleLocked(p.ID, recycleID)
	s.cfg.Projects = append(s.cfg.Projects[:idx], s.cfg.Projects[idx+1:]...)
	if err := s.save(); err != nil {
		return err
	}
	s.noteCatalogDrop(projectID)
	return nil
}

// RenameProject 改项目显示名并搬磁盘目录（含版本库）。有进行中的上传时拒绝。
func (s *Store) RenameProject(id, newName string) (*Project, error) {
	dir, err := SanitizeName(newName)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.projectByIDLocked(id)
	if err != nil {
		return nil, err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		return nil, err
	}
	newRel := projectDirOf(p.Type, dir)
	if p.Name == dir && p.Dir == newRel {
		return p, nil
	}
	for _, x := range s.cfg.Projects {
		if x.ShareID == p.ShareID && x.ID != id && x.Dir == newRel {
			return nil, ErrExists
		}
	}
	if s.hasActiveUploads("", id) {
		return nil, ErrUploading
	}
	oldDir, oldName := p.Dir, p.Name
	src := s.projectAbsDir(sh.Dir, oldDir)
	dst := s.projectAbsDir(sh.Dir, newRel)
	if fileOrDirExists(dst) {
		return nil, ErrExists
	}
	if err := renameIfExists(src, dst); err != nil {
		return nil, fmt.Errorf("搬项目目录失败: %w", err)
	}
	verSrc := s.projectVerAbs(sh.Dir, oldDir)
	verDst := s.projectVerAbs(sh.Dir, newRel)
	if err := renameIfExists(verSrc, verDst); err != nil {
		_ = renameIfExists(dst, src)
		return nil, fmt.Errorf("搬版本库失败: %w", err)
	}
	p.Name = dir
	p.Dir = newRel
	s.rewriteRecycleWhere(recyclePrefix(sh.Name, p.Type, oldName), recyclePrefix(sh.Name, p.Type, dir))
	if err := s.save(); err != nil {
		p.Name, p.Dir = oldName, oldDir
		_ = renameIfExists(verDst, verSrc)
		_ = renameIfExists(dst, src)
		return nil, err
	}
	s.noteCatalogProject(id)
	return p, nil
}

// MoveProject 把项目从当前共享搬到另一个项目共享。目录、操作记录和版本库一起走。
// 目标共享有业务类型、且原类型在那边不存在时，调用方应改用 MoveProjectTo 指定类型。
func (s *Store) MoveProject(id, destShareID, who string) (*Project, error) {
	return s.MoveProjectTo(id, destShareID, "", who)
}

// MoveProjectTo 搬到另一个共享，并落到 destType。destType 为空时尽量保留原类型。
func (s *Store) MoveProjectTo(id, destShareID, destType, who string) (*Project, error) {
	s.mu.Lock()
	p, fromName, toName, err := s.moveProjectLocked(id, destShareID, destType)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	s.AppendProjectActivity(id, FormatActivity("", p.Name, who,
		"从「"+fromName+"」移动到「"+toName+"」"))
	return p, nil
}

func (s *Store) moveProjectLocked(id, destShareID, destType string) (p *Project, fromName, toName string, err error) {
	p, err = s.projectByIDLocked(id)
	if err != nil {
		return nil, "", "", err
	}
	from, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		return nil, "", "", err
	}
	if from.IsScan() {
		return nil, "", "", ErrScanShare
	}
	dest, err := s.shareByIDLocked(destShareID)
	if err != nil {
		return nil, "", "", err
	}
	if dest.IsScan() {
		return nil, "", "", ErrScanShare
	}
	if dest.ID == from.ID {
		return nil, "", "", errors.New("项目已在这个共享里")
	}
	if s.hasActiveUploads("", id) {
		return nil, "", "", errors.New("有进行中的上传，请等传完再移动")
	}
	destType, err = s.pickDestTypeLocked(dest, p.Type, destType)
	if err != nil {
		return nil, "", "", err
	}
	newRel := projectDirOf(destType, p.Name)
	for _, x := range s.cfg.Projects {
		if x.ShareID == dest.ID && x.ID != id && x.Dir == newRel {
			return nil, "", "", fmt.Errorf("目标共享已有同名项目「%s」", p.Name)
		}
	}
	src := s.projectAbs(from, p)
	dst := s.projectAbsDir(dest.Dir, newRel)
	if fileOrDirExists(dst) {
		return nil, "", "", fmt.Errorf("目标共享已有同名项目「%s」", p.Name)
	}
	if err := os.MkdirAll(filepath.Join(s.root, dest.Dir), 0o755); err != nil {
		return nil, "", "", err
	}
	if err := renameIfExists(src, dst); err != nil {
		return nil, "", "", fmt.Errorf("搬项目目录失败: %w", err)
	}
	verSrc := s.projectVerAbs(from.Dir, p.Dir)
	verDst := s.projectVerAbs(dest.Dir, newRel)
	if err := renameIfExists(verSrc, verDst); err != nil {
		_ = renameIfExists(dst, src)
		return nil, "", "", fmt.Errorf("搬版本库失败: %w", err)
	}
	oldShare, oldType, oldDir := p.ShareID, p.Type, p.Dir
	p.ShareID = dest.ID
	p.Type = destType
	p.Dir = newRel
	s.rewriteRecycleWhere(recyclePrefix(from.Name, oldType, p.Name), recyclePrefix(dest.Name, destType, p.Name))
	if err := s.save(); err != nil {
		p.ShareID, p.Type, p.Dir = oldShare, oldType, oldDir
		_ = renameIfExists(verDst, verSrc)
		_ = renameIfExists(dst, src)
		return nil, "", "", err
	}
	s.noteCatalogProject(id)
	return p, from.Name, dest.Name, nil
}

// pickDestTypeLocked 决定搬过去后的业务类型。
// 显式指定的必须在目标模板里；没指定时，原类型在目标里就保留，目标没有类型层则改为未分类。
func (s *Store) pickDestTypeLocked(dest *Share, srcType, destType string) (string, error) {
	destType = strings.TrimSpace(destType)
	if destType != "" {
		return s.normalizeTypeLocked(dest, destType)
	}
	if srcType == "" {
		return "", nil
	}
	if containsString(dest.Types, srcType) {
		return srcType, nil
	}
	if len(dest.Types) == 0 {
		return "", nil
	}
	return "", fmt.Errorf("目标共享没有「%s」，请选择业务类型", srcType)
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func replaceString(list []string, old, neu string) []string {
	out := make([]string, len(list))
	for i, x := range list {
		if x == old {
			out[i] = neu
		} else {
			out[i] = x
		}
	}
	return out
}

func removeString(list []string, v string) []string {
	out := list[:0]
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}
