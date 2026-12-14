package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 回收站布局：_系统/回收站/<条目ID>/payload，条目信息在 meta.db。
// payload 可能是文件也可能是整个项目目录。用条目 ID 做目录名，
// 天然避开同名冲突，原名记在数据库里。

type recycleMeta struct {
	ID         string `json:"id"`
	Name       string `json:"name"`  // 原文件名 / 项目名
	Where      string `json:"where"` // 原位置，如 A公司/示例工程三期/初审
	IsDir      bool   `json:"isDir"`
	Size       int64  `json:"size"`
	DeletedAt  string `json:"deletedAt"`
	DeletedBy  string `json:"deletedBy"`
	DeletedDev string `json:"deletedDev,omitempty"` // 删除者设备 ID，用户端只认这个
	Type       string `json:"type,omitempty"`       // 项目原来的业务类型；文件条目为空
}

// RecycleInfo 回收站条目（对外形态）。
type RecycleInfo struct {
	ID         string
	Name       string
	Where      string
	IsDir      bool
	Size       int64
	DeletedAt  string
	DeletedBy  string
	DeletedDev string
}

// RecycleOwnedBy 是否为该设备自己删除的条目。管理员不走这条，旧条目没有设备 ID 时回退比对显示名。
func RecycleOwnedBy(deviceID, label string, it RecycleInfo) bool {
	if it.DeletedDev != "" {
		return it.DeletedDev == deviceID
	}
	return it.DeletedBy != "" && it.DeletedBy == label
}

// moveToRecycleLocked 把 src（文件或目录）移进回收站。调用方须持写锁。
func (s *Store) moveToRecycleLocked(src, where, name, by, deviceID string) error {
	_, err := s.recycleLocked(src, where, name, by, deviceID, "")
	return err
}

// recycleLocked 同 moveToRecycleLocked，返回回收站条目 ID。typ 只在删除项目时记下。
func (s *Store) recycleLocked(src, where, name, by, deviceID, typ string) (string, error) {
	id := newID()
	dir := s.SysPath(RecycleDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	size := st.Size()
	if st.IsDir() {
		size = dirSize(src)
	}
	payload := filepath.Join(dir, "payload")
	if err := os.Rename(src, payload); err != nil {
		// 跨卷或被占用时退化为拷贝后删除
		if err2 := copyAny(src, payload); err2 != nil {
			return "", err
		}
		_ = os.RemoveAll(src)
	}
	m := recycleMeta{
		ID: id, Name: name, Where: where, IsDir: st.IsDir(),
		Size: size, DeletedAt: now(), DeletedBy: by, DeletedDev: deviceID,
		Type: typ,
	}
	return id, s.insertRecycleMeta(m)
}

// ListRecycle 列出回收站，最近删除的在前。
func (s *Store) ListRecycle() []RecycleInfo {
	items, err := s.listRecycleMeta()
	if err != nil {
		return nil
	}
	out := make([]RecycleInfo, 0, len(items))
	for _, m := range items {
		out = append(out, RecycleInfo{
			ID: m.ID, Name: m.Name, Where: m.Where, IsDir: m.IsDir,
			Size: m.Size, DeletedAt: m.DeletedAt, DeletedBy: m.DeletedBy,
			DeletedDev: m.DeletedDev,
		})
	}
	return out
}

// RecycleByID 按条目 ID 取回收站记录。
func (s *Store) RecycleByID(id string) (RecycleInfo, error) {
	m, err := s.readRecycleMeta(id)
	if err != nil {
		return RecycleInfo{}, ErrNotFound
	}
	return RecycleInfo{
		ID: m.ID, Name: m.Name, Where: m.Where, IsDir: m.IsDir,
		Size: m.Size, DeletedAt: m.DeletedAt, DeletedBy: m.DeletedBy,
		DeletedDev: m.DeletedDev,
	}, nil
}

// RestoreRecycle 把回收站条目放回原位。原位置已被占用时自动改名。
// 文件还原到原分类；项目还原时重建元数据并搬回共享目录。
func (s *Store) RestoreRecycle(id string) error {
	m, err := s.readRecycleMeta(id)
	if err != nil {
		return ErrNotFound
	}
	s.mu.Lock()
	if m.IsDir {
		err = s.restoreRecycleProjectLocked(m)
	} else {
		err = s.restoreRecycleFileLocked(m)
	}
	s.mu.Unlock()
	if err == nil {
		s.noteCatalogRebuild()
	}
	return err
}

func (s *Store) restoreRecycleFileLocked(m *recycleMeta) error {
	sh, p, category, relDir, err := s.locateByNamesLocked(m.Where)
	if err != nil {
		return err
	}
	dstDir := s.projectAbs(sh, p, category)
	if segs, e := SplitRel(relDir); e == nil && len(segs) > 0 {
		dstDir = filepath.Join(append([]string{dstDir}, segs...)...)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	name := UniqueName(m.Name, func(n string) bool { return fileExists(filepath.Join(dstDir, n)) })
	src := s.SysPath(RecycleDir, m.ID, "payload")
	if err := os.Rename(src, filepath.Join(dstDir, name)); err != nil {
		return err
	}
	return s.removeRecycle(m.ID)
}

func (s *Store) restoreRecycleProjectLocked(m *recycleMeta) error {
	shareName, _, _ := strings.Cut(m.Where, "/")
	sh, err := s.shareByNameLocked(shareName)
	if err != nil {
		return errors.New("原共享已不存在: " + shareName)
	}
	if sh.IsScan() {
		return errors.New("扫描共享不能还原项目")
	}
	base, err := SanitizeName(m.Name)
	if err != nil {
		return err
	}
	typ := s.restoreProjectTypeLocked(sh, m)
	dir := UniqueName(base, func(n string) bool {
		rel := projectDirOf(typ, n)
		for _, p := range s.cfg.Projects {
			if p.ShareID == sh.ID && p.Dir == rel {
				return true
			}
		}
		return fileOrDirExists(s.projectAbsDir(sh.Dir, rel))
	})
	rel := projectDirOf(typ, dir)
	src := s.SysPath(RecycleDir, m.ID, "payload")
	dst := s.projectAbsDir(sh.Dir, rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		if err2 := copyAny(src, dst); err2 != nil {
			return err
		}
		_ = os.RemoveAll(src)
	}
	cats := listDirNames(dst)
	if len(cats) == 0 {
		cats = append([]string(nil), sh.Categories...)
	}
	p := &Project{
		ID:         newID(),
		ShareID:    sh.ID,
		Name:       dir,
		Dir:        rel,
		Type:       typ,
		Categories: cats,
		CreatedBy:  m.DeletedBy,
		CreatedAt:  now(),
	}
	s.cfg.Projects = append(s.cfg.Projects, p)
	if err := s.save(); err != nil {
		_ = os.Rename(dst, src)
		s.cfg.Projects = s.cfg.Projects[:len(s.cfg.Projects)-1]
		return err
	}
	s.restoreTasksLocked(m.ID, p.ID)
	return s.removeRecycle(m.ID)
}

func listDirNames(p string) []string {
	entries, err := os.ReadDir(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if e.Name() == ActivityLogName || e.Name() == SysDir {
			continue
		}
		name, err := SanitizeName(e.Name())
		if err != nil {
			continue
		}
		out = append(out, name)
	}
	return out
}

// restoreProjectTypeLocked 还原项目时决定业务类型。类型已被删掉则落到未分类。
// 旧回收站记录只有「共享/项目」，没有 Type 字段。
func (s *Store) restoreProjectTypeLocked(sh *Share, m *recycleMeta) string {
	typ := strings.TrimSpace(m.Type)
	if typ == "" {
		parts := strings.Split(m.Where, "/")
		if len(parts) == 3 && parts[2] == m.Name && containsString(sh.Types, parts[1]) {
			typ = parts[1]
		}
	}
	if typ != "" && !containsString(sh.Types, typ) {
		return ""
	}
	return typ
}

// locateByNamesLocked 按「共享名/项目名/分类[/相对目录]」定位。
// 有业务类型时是「共享名/类型/项目名/分类[/相对目录]」。
// 回收站里存的是名字而非 ID，因为 ID 可能在删除后被清理掉（比如整个共享被删）。
func (s *Store) locateByNamesLocked(where string) (*Share, *Project, string, string, error) {
	parts := strings.Split(where, "/")
	if len(parts) < 3 {
		return nil, nil, "", "", errors.New("原位置信息不完整，无法自动还原")
	}
	var sh *Share
	for _, x := range s.cfg.Shares {
		if x.Name == parts[0] {
			sh = x
			break
		}
	}
	if sh == nil {
		return nil, nil, "", "", errors.New("原共享已不存在: " + parts[0])
	}
	if len(parts) >= 4 {
		if p := s.projectByTypeNameLocked(sh.ID, parts[1], parts[2]); p != nil {
			if !containsString(p.Categories, parts[3]) {
				return nil, nil, "", "", errors.New("原分类已不存在: " + parts[3])
			}
			return sh, p, parts[3], strings.Join(parts[4:], "/"), nil
		}
	}
	var matches []*Project
	for _, x := range s.cfg.Projects {
		if x.ShareID == sh.ID && x.Name == parts[1] {
			matches = append(matches, x)
		}
	}
	if len(matches) == 0 {
		return nil, nil, "", "", errors.New("原项目已不存在: " + parts[1])
	}
	if len(matches) > 1 {
		return nil, nil, "", "", errors.New("有多个同名项目「" + parts[1] + "」，无法自动还原")
	}
	p := matches[0]
	if !containsString(p.Categories, parts[2]) {
		return nil, nil, "", "", errors.New("原分类已不存在: " + parts[2])
	}
	relDir := strings.Join(parts[3:], "/")
	return sh, p, parts[2], relDir, nil
}

// PurgeRecycle 清掉超过保留天数的条目。储存端每天跑一次。
func (s *Store) PurgeRecycle(days int) int {
	if days <= 0 {
		return 0
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	items, err := s.listRecycleMeta()
	if err != nil {
		return 0
	}
	n := 0
	for _, m := range items {
		t, err := time.ParseInLocation(TimeFormat, m.DeletedAt, time.Local)
		if err != nil || t.After(cutoff) {
			continue
		}
		if s.removeRecycle(m.ID) == nil {
			n++
		}
	}
	return n
}

// PurgeRecycleItem 从回收站彻底删除一条，不可恢复。
func (s *Store) PurgeRecycleItem(id string) error {
	if _, err := s.readRecycleMeta(id); err != nil {
		return ErrNotFound
	}
	return s.removeRecycle(id)
}

// ---------------------------------------------------------------------------
// 文件工具
// ---------------------------------------------------------------------------

const copyTempPrefix = ".xt-project-copy-"

// IsCopyTemp recognizes only the storage service's own atomic-copy staging names.
func IsCopyTemp(name string) bool {
	const suffix = ".part"
	if len(name) != len(copyTempPrefix)+16+len(suffix) || !strings.HasPrefix(name, copyTempPrefix) || !strings.HasSuffix(name, suffix) {
		return false
	}
	for _, c := range name[len(copyTempPrefix) : len(name)-len(suffix)] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dst), copyTempPrefix+newID()+".part")
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyAny(src, dst string) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return copyFile(src, dst)
	}
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(p, target)
	})
}

// rewriteRecycleWhere 改名后同步回收站里的原位置文案，否则按名字还原会找不到。
// 调用方须持写锁。oldPrefix/newPrefix 是「共享名/」或「共享名/项目名」。
func (s *Store) rewriteRecycleWhere(oldPrefix, newPrefix string) {
	if oldPrefix == "" || oldPrefix == newPrefix {
		return
	}
	items, err := s.listRecycleMeta()
	if err != nil {
		return
	}
	for _, m := range items {
		hit := m.Where == oldPrefix || strings.HasPrefix(m.Where, oldPrefix+"/")
		if strings.HasSuffix(oldPrefix, "/") {
			hit = strings.HasPrefix(m.Where, oldPrefix)
		}
		if !hit {
			continue
		}
		m.Where = newPrefix + strings.TrimPrefix(m.Where, oldPrefix)
		_, _ = s.db.Exec(`UPDATE recycle_items SET where_path=? WHERE id=?`, m.Where, m.ID)
	}
}

func dirSize(p string) int64 {
	var total int64
	_ = filepath.Walk(p, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
