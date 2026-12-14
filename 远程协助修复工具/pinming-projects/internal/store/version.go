package store

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 版本库布局：_系统/版本库/<共享>/<项目>/<分类>[/<相对目录>...]/<原文件名>/<时间戳><扩展名>
//
// 每个原文件一个目录，而不是把时间戳拼进文件名——文件名本身可能含有任何字符，
// 拼接后再解析必然出歧义。一个目录一个文件，还原时不用猜。

const versionStamp = "20060102-150405"

// versionDirFor 某个文件的版本目录。name 为 "." 时表示该相对路径本身（文件夹树）。
func (s *Store) versionDirFor(sh *Share, p *Project, category, relDir, name string) string {
	cat := category
	if strings.TrimSpace(cat) == "" {
		cat = RootVersionDir
	}
	parts := append([]string{VersionsDir, sh.Dir}, projectRelParts(p)...)
	parts = append(parts, cat)
	if segs, err := SplitRel(relDir); err == nil {
		parts = append(parts, segs...)
	}
	if name != "" && name != "." {
		parts = append(parts, name)
	}
	return s.SysPath(parts...)
}

// relocateVersions 把源分类下该文件的版本目录挪到目标分类。相对目录一并带走。
func (s *Store) relocateVersions(sh *Share, p *Project, srcCat, dstCat, relDir, name string) error {
	return s.relocateVersionTree(
		s.versionDirFor(sh, p, srcCat, relDir, name),
		s.versionDirFor(sh, p, dstCat, relDir, name),
	)
}

func (s *Store) relocateVersionTree(src, dst string) error {
	if src == dst {
		return nil
	}
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	if _, err := os.Stat(dst); err != nil {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.Rename(src, dst)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		from := filepath.Join(src, e.Name())
		to := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := s.relocateVersionTree(from, to); err != nil {
				return err
			}
			continue
		}
		if fileExists(to) {
			to = filepath.Join(dst, e.Name()+".from-rename")
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
	}
	_ = os.Remove(src)
	return nil
}

// countVersions 数某文件有几个历史版本。verParent 是分类级版本目录。
func countVersions(verParent, name string) int {
	entries, err := os.ReadDir(filepath.Join(verParent, name))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			n++
		}
	}
	return n
}

// ArchiveExisting 把即将被覆盖的旧文件拷进版本库，并按保留数裁剪。
// 项目目录里的当前文件仍保留，由 rotateSidecars 改成旁路名。
// 目标文件不存在时直接返回 false。
func (s *Store) ArchiveExisting(ref *FileRef, keep int) (bool, error) {
	if ref.IsScan() {
		return false, ErrScanShare
	}
	if IsActivityLog(ref.Category, ref.RelDir, ref.Name) {
		return false, nil
	}
	if _, err := os.Stat(ref.Path); err != nil {
		return false, nil
	}
	dir := s.versionDirFor(ref.Share, ref.Project, ref.Category, ref.RelDir, ref.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	ext := filepath.Ext(ref.Name)
	dst := filepath.Join(dir, time.Now().Format(versionStamp)+ext)
	// 同秒内重复覆盖时加序号，避免互相顶掉
	for i := 2; fileExists(dst) && i < 100; i++ {
		dst = filepath.Join(dir, time.Now().Format(versionStamp)+"-"+itoa(i)+ext)
	}
	if err := copyFile(ref.Path, dst); err != nil {
		return false, err
	}
	s.pruneVersions(dir, keep)
	return true, nil
}

// pruneVersions 只保留最新的 keep 个版本，其余删除。
func (s *Store) pruneVersions(dir string, keep int) {
	if keep < KeepVersionsMin {
		keep = KeepVersionsMin
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return
	}
	// 文件名以时间戳开头，字典序即时间序
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, n := range names[keep:] {
		_ = os.Remove(filepath.Join(dir, n))
	}
}

// VersionInfo 一个历史版本。
type VersionInfo struct {
	ID      string
	Name    string
	Size    int64
	SavedAt string
}

// EncodeVersionID 版本句柄 = 文件句柄 + 版本文件名。
func EncodeVersionID(fileID, verName string) string {
	return fileID + "." + base64.RawURLEncoding.EncodeToString([]byte(verName))
}

// DecodeVersionID 拆回文件句柄与版本文件名。
func DecodeVersionID(id string) (fileID, verName string, err error) {
	i := strings.LastIndex(id, ".")
	if i <= 0 {
		return "", "", ErrBadFileID
	}
	b, e := base64.RawURLEncoding.DecodeString(id[i+1:])
	if e != nil {
		return "", "", ErrBadFileID
	}
	verName = string(b)
	// 版本文件名由服务端生成，不该含分隔符；含了就是被构造过
	if strings.ContainsAny(verName, `/\`) || verName == "." || verName == ".." {
		return "", "", ErrBadFileID
	}
	return id[:i], verName, nil
}

// ListVersions 列出某文件的历史版本，最新在前。
func (s *Store) ListVersions(fileID string) ([]VersionInfo, error) {
	ref, err := s.ResolveFile(fileID)
	if err != nil {
		return nil, err
	}
	if ref.IsScan() {
		return []VersionInfo{}, nil
	}
	dir := s.versionDirFor(ref.Share, ref.Project, ref.Category, ref.RelDir, ref.Name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []VersionInfo{}, nil
	}
	out := make([]VersionInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, VersionInfo{
			ID:      EncodeVersionID(fileID, e.Name()),
			Name:    e.Name(),
			Size:    fi.Size(),
			SavedAt: fi.ModTime().Format(TimeFormat),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// VersionPath 校验并返回某个历史版本的磁盘路径（供下载历史版本）。
func (s *Store) VersionPath(versionID string) (*FileRef, string, error) {
	fileID, verName, err := DecodeVersionID(versionID)
	if err != nil {
		return nil, "", err
	}
	ref, err := s.ResolveFile(fileID)
	if err != nil {
		return nil, "", err
	}
	if ref.IsScan() {
		return nil, "", ErrScanShare
	}
	dir := s.versionDirFor(ref.Share, ref.Project, ref.Category, ref.RelDir, ref.Name)
	full, err := SafeJoin(dir, verName)
	if err != nil {
		return nil, "", err
	}
	if !fileExists(full) {
		return nil, "", ErrNotFound
	}
	return ref, full, nil
}

// RestoreVersion 把某个历史版本恢复为当前文件。
// 当前文件本身先存一份进版本库，所以还原操作也是可撤销的。
func (s *Store) RestoreVersion(versionID string, keep int) error {
	ref, verPath, err := s.VersionPath(versionID)
	if err != nil {
		return err
	}
	if _, err := s.overwritePrepare(ref, keep); err != nil {
		return err
	}
	// 版本库是 copy 语义：还原后历史版本仍然留着，避免来回还原丢数据
	return copyFile(verPath, ref.Path)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
