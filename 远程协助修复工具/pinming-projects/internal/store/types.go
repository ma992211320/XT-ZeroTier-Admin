package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProjectTypeResult 批量改业务类型时，每个项目的结果。
type ProjectTypeResult struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// projectDirOf 项目相对共享目录的存储形式。类型为空时就是项目名。
func projectDirOf(typ, name string) string {
	if typ == "" {
		return name
	}
	return typ + "/" + name
}

// projectRelParts 把 Project.Dir 拆成路径段。Dir 里的 / 是类型和项目名的分隔，不是本机分隔符。
func projectRelParts(p *Project) []string {
	raw := ""
	if p != nil {
		raw = strings.TrimSpace(p.Dir)
		if raw == "" {
			raw = strings.TrimSpace(p.Name)
		}
	}
	raw = strings.ReplaceAll(raw, "\\", "/")
	var out []string
	for _, seg := range strings.Split(raw, "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		out = append(out, seg)
	}
	if len(out) == 0 && p != nil && strings.TrimSpace(p.Name) != "" {
		return []string{p.Name}
	}
	return out
}

func splitStoredDir(dir string) []string {
	return projectRelParts(&Project{Dir: dir})
}

// projectAbs 项目目录，或再往下若干段（分类、文件名）。
func (s *Store) projectAbs(sh *Share, p *Project, extra ...string) string {
	parts := []string{s.root, sh.Dir}
	parts = append(parts, projectRelParts(p)...)
	parts = append(parts, extra...)
	return filepath.Join(parts...)
}

// projectAbsDir 用已经算好的相对目录（「类型/项目名」）拼绝对路径。
func (s *Store) projectAbsDir(shareDir, rel string, extra ...string) string {
	parts := []string{s.root, shareDir}
	parts = append(parts, splitStoredDir(rel)...)
	parts = append(parts, extra...)
	return filepath.Join(parts...)
}

// projectVerAbs 版本库里该项目的目录。
func (s *Store) projectVerAbs(shareDir, rel string, extra ...string) string {
	parts := []string{VersionsDir, shareDir}
	parts = append(parts, splitStoredDir(rel)...)
	parts = append(parts, extra...)
	return s.SysPath(parts...)
}

func projectRecycleWhere(sh *Share, p *Project) string {
	if p != nil && p.Type != "" {
		return sh.Name + "/" + p.Type + "/" + p.Name
	}
	return sh.Name + "/" + p.Name
}

func fileRecycleWhere(sh *Share, p *Project, category, rel string) string {
	if p != nil && p.Type != "" {
		return joinWhere(sh.Name, p.Type, p.Name, category, rel)
	}
	return joinWhere(sh.Name, p.Name, category, rel)
}

func (s *Store) typeHasProjectsLocked(shareID, typ string) bool {
	for _, p := range s.cfg.Projects {
		if p.ShareID == shareID && p.Type == typ {
			return true
		}
	}
	return false
}

func (s *Store) projectByTypeNameLocked(shareID, typ, name string) *Project {
	for _, p := range s.cfg.Projects {
		if p.ShareID == shareID && p.Type == typ && p.Name == name {
			return p
		}
	}
	return nil
}

// sanitizeTypes 校验业务类型模板。空列表表示这个共享不用业务类型。
func sanitizeTypes(in []string) ([]string, error) {
	in = dedupStrings(in)
	out := make([]string, 0, len(in))
	for _, c := range in {
		n, err := SanitizeName(c)
		if err != nil {
			return nil, fmt.Errorf("业务类型「%s」不可用: %w", c, err)
		}
		out = append(out, n)
	}
	return out, nil
}

func (s *Store) normalizeTypeLocked(sh *Share, typ string) (string, error) {
	typ = strings.TrimSpace(typ)
	if typ == "" {
		return "", nil
	}
	n, err := SanitizeName(typ)
	if err != nil {
		return "", err
	}
	if !containsString(sh.Types, n) {
		return "", fmt.Errorf("业务类型「%s」不在共享「%s」里", n, sh.Name)
	}
	return n, nil
}

// SetShareTypes 整体替换业务类型模板。正在使用的类型不能删。
func (s *Store) SetShareTypes(id string, types []string) (*Share, error) {
	cleaned, err := sanitizeTypes(types)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.shareByIDLocked(id)
	if err != nil {
		return nil, err
	}
	if sh.IsScan() {
		return nil, ErrScanShare
	}
	for _, old := range sh.Types {
		if !containsString(cleaned, old) && s.typeHasProjectsLocked(sh.ID, old) {
			return nil, fmt.Errorf("业务类型「%s」下还有项目，请先改类型或移走", old)
		}
	}
	sh.Types = cleaned
	if err := s.save(); err != nil {
		return nil, err
	}
	return sh, nil
}

// RenameShareType 改业务类型的名字，磁盘上的类型目录和项目记录一起改。
func (s *Store) RenameShareType(id, oldName, newName string) (*Share, error) {
	oldN, err := SanitizeName(oldName)
	if err != nil {
		return nil, err
	}
	neu, err := SanitizeName(newName)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.shareByIDLocked(id)
	if err != nil {
		return nil, err
	}
	if sh.IsScan() {
		return nil, ErrScanShare
	}
	if !containsString(sh.Types, oldN) {
		return nil, fmt.Errorf("没有业务类型「%s」", oldN)
	}
	if oldN == neu {
		return sh, nil
	}
	if containsString(sh.Types, neu) {
		return nil, ErrExists
	}
	for _, p := range s.cfg.Projects {
		if p.ShareID == sh.ID && p.Type == oldN && s.hasActiveUploads("", p.ID) {
			return nil, ErrUploading
		}
	}
	src := filepath.Join(s.root, sh.Dir, oldN)
	dst := filepath.Join(s.root, sh.Dir, neu)
	if fileOrDirExists(dst) {
		return nil, ErrExists
	}
	if err := renameIfExists(src, dst); err != nil {
		return nil, fmt.Errorf("搬业务类型目录失败: %w", err)
	}
	verSrc := s.SysPath(VersionsDir, sh.Dir, oldN)
	verDst := s.SysPath(VersionsDir, sh.Dir, neu)
	if err := renameIfExists(verSrc, verDst); err != nil {
		_ = renameIfExists(dst, src)
		return nil, fmt.Errorf("搬版本库失败: %w", err)
	}
	var touched []*Project
	for _, p := range s.cfg.Projects {
		if p.ShareID != sh.ID || p.Type != oldN {
			continue
		}
		touched = append(touched, p)
		p.Type = neu
		p.Dir = projectDirOf(neu, p.Name)
		s.rewriteRecycleWhere(sh.Name+"/"+oldN+"/"+p.Name, sh.Name+"/"+neu+"/"+p.Name)
	}
	sh.Types = replaceString(sh.Types, oldN, neu)
	if err := s.save(); err != nil {
		for _, p := range touched {
			p.Type = oldN
			p.Dir = projectDirOf(oldN, p.Name)
		}
		sh.Types = replaceString(sh.Types, neu, oldN)
		_ = renameIfExists(verDst, verSrc)
		_ = renameIfExists(dst, src)
		return nil, err
	}
	s.noteCatalogShare(sh.ID)
	return sh, nil
}

// SetProjectType 把项目改到同一共享的另一个业务类型。typ 为空表示改回未分类。
func (s *Store) SetProjectType(id, typ, who string) (*Project, error) {
	s.mu.Lock()
	p, oldType, err := s.setProjectTypeLocked(id, typ)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	label := p.Type
	if label == "" {
		label = "未分类"
	}
	from := oldType
	if from == "" {
		from = "未分类"
	}
	if from != label {
		s.AppendProjectActivity(id, FormatActivity("", p.Name, who, "业务类型从「"+from+"」改为「"+label+"」"))
	}
	s.noteCatalogProject(id)
	return p, nil
}

func (s *Store) setProjectTypeLocked(id, typ string) (*Project, string, error) {
	p, err := s.projectByIDLocked(id)
	if err != nil {
		return nil, "", err
	}
	sh, err := s.shareByIDLocked(p.ShareID)
	if err != nil {
		return nil, "", err
	}
	if sh.IsScan() {
		return nil, "", ErrScanShare
	}
	typ, err = s.normalizeTypeLocked(sh, typ)
	if err != nil {
		return nil, "", err
	}
	oldType := p.Type
	if typ == oldType {
		return p, oldType, nil
	}
	if s.hasActiveUploads("", id) {
		return nil, "", ErrUploading
	}
	newRel := projectDirOf(typ, p.Name)
	for _, x := range s.cfg.Projects {
		if x.ShareID == p.ShareID && x.ID != id && x.Dir == newRel {
			return nil, "", ErrExists
		}
	}
	dst := s.projectAbsDir(sh.Dir, newRel)
	if fileOrDirExists(dst) {
		return nil, "", ErrExists
	}
	src := s.projectAbs(sh, p)
	if err := renameIfExists(src, dst); err != nil {
		return nil, "", fmt.Errorf("搬项目目录失败: %w", err)
	}
	verSrc := s.projectVerAbs(sh.Dir, p.Dir)
	verDst := s.projectVerAbs(sh.Dir, newRel)
	if err := renameIfExists(verSrc, verDst); err != nil {
		_ = renameIfExists(dst, src)
		return nil, "", fmt.Errorf("搬版本库失败: %w", err)
	}
	oldDir := p.Dir
	p.Type = typ
	p.Dir = newRel
	s.rewriteRecycleWhere(
		recyclePrefix(sh.Name, oldType, p.Name),
		recyclePrefix(sh.Name, typ, p.Name),
	)
	if err := s.save(); err != nil {
		p.Type, p.Dir = oldType, oldDir
		_ = renameIfExists(verDst, verSrc)
		_ = renameIfExists(dst, src)
		return nil, "", err
	}
	if oldType != "" {
		_ = os.Remove(filepath.Join(s.root, sh.Dir, oldType))
	}
	return p, oldType, nil
}

func recyclePrefix(shareName, typ, name string) string {
	if typ == "" {
		return shareName + "/" + name
	}
	return shareName + "/" + typ + "/" + name
}

// SetProjectTypes 批量改业务类型。一个失败不影响其余项目。
func (s *Store) SetProjectTypes(ids []string, typ, who string) []ProjectTypeResult {
	out := make([]ProjectTypeResult, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		p, err := s.SetProjectType(id, typ, who)
		r := ProjectTypeResult{ID: id, OK: err == nil}
		if p != nil {
			r.Name = p.Name
		}
		if err != nil {
			r.Error = err.Error()
			if r.Name == "" {
				if cur, e := s.ProjectByID(id); e == nil {
					r.Name = cur.Name
				}
			}
		}
		out = append(out, r)
	}
	return out
}
