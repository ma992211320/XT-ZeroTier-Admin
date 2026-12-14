package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// KeepVersionsRange 版本保留数的允许区间。
const (
	KeepVersionsMin = 2
	KeepVersionsMax = 8
)

// SharePath 共享在磁盘上的目录。扫描共享返回绑定的外部路径。
func (s *Store) SharePath(sh *Share) string {
	if sh.IsScan() {
		return sh.ExternalPath
	}
	return filepath.Join(s.root, sh.Dir)
}

// ListShares 返回全部共享（按管理员设定的顺序，相同时再按名称）。
func (s *Store) ListShares() []*Share {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Share, len(s.cfg.Shares))
	copy(out, s.cfg.Shares)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Sort != out[j].Sort {
			return out[i].Sort < out[j].Sort
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (s *Store) nextShareSortLocked() int {
	max := -1
	for _, sh := range s.cfg.Shares {
		if sh != nil && sh.Sort > max {
			max = sh.Sort
		}
	}
	return max + 1
}

// ReorderShares 按 ids 重排全部共享。必须恰好覆盖现有共享且无重复。
func (s *Store) ReorderShares(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ids) != len(s.cfg.Shares) {
		return fmt.Errorf("共享顺序无效：数量对不上")
	}
	byID := make(map[string]*Share, len(s.cfg.Shares))
	for _, sh := range s.cfg.Shares {
		byID[sh.ID] = sh
	}
	seen := make(map[string]bool, len(ids))
	ordered := make([]*Share, 0, len(ids))
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return fmt.Errorf("共享顺序无效")
		}
		sh, ok := byID[id]
		if !ok {
			return ErrNotFound
		}
		seen[id] = true
		sh.Sort = i
		ordered = append(ordered, sh)
	}
	s.cfg.Shares = ordered
	return s.save()
}

// ShareByID 按 ID 取共享。
func (s *Store) ShareByID(id string) (*Share, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.shareByIDLocked(id)
}

func (s *Store) shareByIDLocked(id string) (*Share, error) {
	for _, sh := range s.cfg.Shares {
		if sh.ID == id {
			return sh, nil
		}
	}
	return nil, ErrNotFound
}

// ShareByName 按显示名取共享。
func (s *Store) ShareByName(name string) (*Share, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.shareByNameLocked(name)
}

func (s *Store) shareByNameLocked(name string) (*Share, error) {
	for _, sh := range s.cfg.Shares {
		if sh.Name == name {
			return sh, nil
		}
	}
	return nil, ErrNotFound
}

// CreateShare 新建共享：建目录、写元数据。分类模板为空时用默认全集。
func (s *Store) CreateShare(name string, categories []string, keepVer int) (*Share, error) {
	dir, err := SanitizeShareName(name)
	if err != nil {
		return nil, err
	}
	cats, err := sanitizeCategories(categories)
	if err != nil {
		return nil, err
	}
	if keepVer < KeepVersionsMin || keepVer > KeepVersionsMax {
		keepVer = s.Settings().KeepVersions
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sh := range s.cfg.Shares {
		if sh.Name == dir || sh.Dir == dir {
			return nil, ErrExists
		}
	}
	full := filepath.Join(s.root, dir)
	if err := os.MkdirAll(full, 0o755); err != nil {
		return nil, fmt.Errorf("建共享目录失败: %w", err)
	}
	sh := &Share{
		ID:         newID(),
		Name:       dir,
		Dir:        dir,
		Categories: cats,
		KeepVer:    keepVer,
		Sort:       s.nextShareSortLocked(),
		CreatedAt:  now(),
	}
	s.cfg.Shares = append(s.cfg.Shares, sh)
	if err := s.save(); err != nil {
		return nil, err
	}
	return sh, nil
}

// UpdateShare 改分类模板和版本保留数。改名走 RenameShare。
func (s *Store) UpdateShare(id string, categories []string, keepVer int) (*Share, error) {
	cats, err := sanitizeCategories(categories)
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
	sh.Categories = cats
	if keepVer >= KeepVersionsMin && keepVer <= KeepVersionsMax {
		sh.KeepVer = keepVer
	}
	if err := s.save(); err != nil {
		return nil, err
	}
	return sh, nil
}

// SetShareNoCreate 设置该共享是否禁止新建项目。改分类/改版本不会碰到这个开关。
func (s *Store) SetShareNoCreate(id string, noCreate bool) (*Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.shareByIDLocked(id)
	if err != nil {
		return nil, err
	}
	if sh.IsScan() {
		return nil, ErrScanShare
	}
	sh.NoCreate = noCreate
	if err := s.save(); err != nil {
		return nil, err
	}
	return sh, nil
}

// RenameShare 改共享显示名并搬磁盘目录（含版本库）。有进行中的上传时拒绝。
func (s *Store) RenameShare(id, newName string) (*Share, error) {
	dir, err := SanitizeShareName(newName)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.shareByIDLocked(id)
	if err != nil {
		return nil, err
	}
	if sh.Name == dir && (sh.IsScan() || sh.Dir == dir) {
		return sh, nil
	}
	for _, x := range s.cfg.Shares {
		if x.ID != id && (x.Name == dir || x.Dir == dir) {
			return nil, ErrExists
		}
	}
	if s.hasActiveUploads(id, "") {
		return nil, ErrUploading
	}
	if sh.IsScan() {
		oldName := sh.Name
		sh.Name = dir
		if err := s.save(); err != nil {
			sh.Name = oldName
			return nil, err
		}
		s.noteCatalogScan(id)
		return sh, nil
	}
	oldDir, oldName := sh.Dir, sh.Name
	src := filepath.Join(s.root, oldDir)
	dst := filepath.Join(s.root, dir)
	if fileOrDirExists(dst) {
		return nil, ErrExists
	}
	if err := renameIfExists(src, dst); err != nil {
		return nil, fmt.Errorf("搬共享目录失败: %w", err)
	}
	verSrc := s.SysPath(VersionsDir, oldDir)
	verDst := s.SysPath(VersionsDir, dir)
	if err := renameIfExists(verSrc, verDst); err != nil {
		_ = renameIfExists(dst, src)
		return nil, fmt.Errorf("搬版本库失败: %w", err)
	}
	sh.Name = dir
	sh.Dir = dir
	s.rewriteRecycleWhere(oldName+"/", dir+"/")
	if err := s.save(); err != nil {
		sh.Name, sh.Dir = oldName, oldDir
		_ = renameIfExists(verDst, verSrc)
		_ = renameIfExists(dst, src)
		return nil, err
	}
	s.noteCatalogShare(id)
	return sh, nil
}

// DeleteShare 删除共享。为防误删，必须先把里面的项目清空。
func (s *Store) DeleteShare(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, sh := range s.cfg.Shares {
		if sh.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	for _, p := range s.cfg.Projects {
		if p.ShareID == id {
			return fmt.Errorf("共享下还有项目，请先删除或转移项目")
		}
	}
	sh := s.cfg.Shares[idx]
	// 项目共享：空目录无害，误操作也不会丢文件。扫描共享不碰绑定目录。
	if !sh.IsScan() {
		_ = os.Remove(filepath.Join(s.root, sh.Dir))
	}

	s.cfg.Shares = append(s.cfg.Shares[:idx], s.cfg.Shares[idx+1:]...)
	for _, d := range s.cfg.Devices {
		delete(d.Perms, id)
	}
	if err := s.save(); err != nil {
		return err
	}
	s.noteCatalogDropShare(id)
	return nil
}

// sanitizeCategories 校验分类模板。为空则回落到默认全集。
func sanitizeCategories(in []string) ([]string, error) {
	in = dedupStrings(in)
	if len(in) == 0 {
		return append([]string(nil), defaultCategories...), nil
	}
	out := make([]string, 0, len(in))
	for _, c := range in {
		n, err := SanitizeName(c)
		if err != nil {
			return nil, fmt.Errorf("分类「%s」不可用: %w", c, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// defaultCategories 与 proto.DefaultCategories 保持一致。
// store 不反向依赖 proto，这里独立留一份。
var defaultCategories = []string{
	"项目资料", "报告存档", "初审", "终审", "中标通知书存档", "合同存档",
}

// defaultTypes 新建项目共享时的默认业务类型。每个共享一份，可增删改名。
var defaultTypes = []string{
	"结算审核", "结算复审", "预算审核", "预算编制",
	"概算审核", "招标控制价", "概算编制", "清单编制",
}

// DefaultCategories 返回默认分类模板副本。
func DefaultCategories() []string {
	return append([]string(nil), defaultCategories...)
}

// DefaultTypes 返回默认业务类型副本。
func DefaultTypes() []string {
	return append([]string(nil), defaultTypes...)
}

func fileOrDirExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// renameIfExists 源不存在则视为成功（新建后尚未写文件、或没有版本库）。
func renameIfExists(src, dst string) error {
	if src == dst {
		return nil
	}
	if _, err := os.Stat(src); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.Rename(src, dst)
}
