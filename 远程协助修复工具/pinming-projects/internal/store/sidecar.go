package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const sidecarScanMax = 32

// SidecarMaxIndex 旁路最大序号。(1)～(9) 加上当前原名共 10 份。
const SidecarMaxIndex = 9

// ErrSidecarLimit 同名旁路已满，拒绝再覆盖上传。
var ErrSidecarLimit = errors.New("已达上传上限")

// SidecarName 项目夹内历史旁路名：报告.doc → 报告(1).doc。
func SidecarName(name string, n int) string {
	if n < 1 {
		n = 1
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return stem + "(" + itoa(n) + ")" + ext
}

// ParseSidecar 解析「原名(序号).ext」。不是旁路格式时 ok=false。
func ParseSidecar(name string) (base string, index int, ok bool) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	i := strings.LastIndex(stem, "(")
	if i <= 0 || !strings.HasSuffix(stem, ")") {
		return "", 0, false
	}
	if stem[i-1] == ' ' {
		return "", 0, false
	}
	num := stem[i+1 : len(stem)-1]
	idx, good := parseSidecarIndex(num)
	if !good {
		return "", 0, false
	}
	return stem[:i] + ext, idx, true
}

func parseSidecarIndex(s string) (int, bool) {
	if s == "" || len(s) > 4 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if n < 1 || itoa(n) != s {
		return 0, false
	}
	return n, true
}

// IsActivityLog 是否为项目根的操作记录文件。
func IsActivityLog(category, relDir, name string) bool {
	return strings.TrimSpace(category) == "" && strings.TrimSpace(relDir) == "" && name == ActivityLogName
}

func hiddenSidecarInDir(dir, name string) bool {
	base, _, ok := ParseSidecar(name)
	if !ok {
		return false
	}
	return fileExists(filepath.Join(dir, base))
}

func (s *Store) hiddenFromUsers(ref *FileRef) bool {
	if ref == nil || ref.IsScan() {
		return false
	}
	if IsActivityLog(ref.Category, ref.RelDir, ref.Name) {
		return true
	}
	if ref.Name == "" || ref.Name == "." {
		return false
	}
	return hiddenSidecarInDir(filepath.Dir(ref.Path), ref.Name)
}

func clampKeep(keep int) int {
	if keep < KeepVersionsMin {
		return KeepVersionsMin
	}
	if keep > KeepVersionsMax {
		return KeepVersionsMax
	}
	return keep
}

func sidecarFolderLabel(category, relDir string) string {
	cat := strings.TrimSpace(category)
	rel := strings.Trim(strings.ReplaceAll(strings.TrimSpace(relDir), "\\", "/"), "/")
	rel = strings.ReplaceAll(rel, "/", " / ")
	if cat == "" {
		return rel
	}
	if rel == "" {
		return cat
	}
	return cat + " / " + rel
}

func sidecarLimitError(folder, name string) error {
	loc := strings.TrimSpace(folder)
	msg := ""
	if loc == "" {
		msg = "「" + name + "」已达上传上限，请联系管理员处理"
	} else {
		msg = "「" + loc + " / " + name + "」已达上传上限，请联系管理员处理"
	}
	return sidecarLimitErr{msg: msg}
}

type sidecarLimitErr struct{ msg string }

func (e sidecarLimitErr) Error() string { return e.msg }
func (e sidecarLimitErr) Unwrap() error { return ErrSidecarLimit }

func sidecarAtCap(dir, name string) bool {
	if dir == "" || name == "" || name == "." {
		return false
	}
	return fileExists(filepath.Join(dir, SidecarName(name, SidecarMaxIndex)))
}

// rotateSidecars 当前文件改名为 (1)，原旁路顺延。已有 (9) 时拒绝，不再删最老一份。
// 调用前须已把当前内容拷进版本库，且当前文件仍在原路径。
func (s *Store) rotateSidecars(ref *FileRef, keep int) error {
	_ = keep
	if ref == nil || ref.IsScan() || ref.Name == "" || ref.Name == "." {
		return nil
	}
	if IsActivityLog(ref.Category, ref.RelDir, ref.Name) {
		return nil
	}
	if !fileExists(ref.Path) {
		return nil
	}
	dir := filepath.Dir(ref.Path)
	if sidecarAtCap(dir, ref.Name) {
		return sidecarLimitError(sidecarFolderLabel(ref.Category, ref.RelDir), ref.Name)
	}
	for i := SidecarMaxIndex - 1; i >= 1; i-- {
		src := filepath.Join(dir, SidecarName(ref.Name, i))
		if !fileExists(src) {
			continue
		}
		dst := filepath.Join(dir, SidecarName(ref.Name, i+1))
		if fileExists(dst) {
			_ = os.Remove(dst)
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	dst := filepath.Join(dir, SidecarName(ref.Name, 1))
	if fileExists(dst) {
		_ = os.Remove(dst)
	}
	return os.Rename(ref.Path, dst)
}

func (s *Store) renameSidecars(dir, oldName, newName string) error {
	if oldName == "" || oldName == "." || oldName == newName {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type pair struct{ src, dst string }
	var moves []pair
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		base, idx, ok := ParseSidecar(e.Name())
		if !ok || base != oldName {
			continue
		}
		dstName := SidecarName(newName, idx)
		dst := filepath.Join(dir, dstName)
		if fileOrDirExists(dst) {
			return ErrExists
		}
		moves = append(moves, pair{filepath.Join(dir, e.Name()), dst})
	}
	for _, m := range moves {
		if err := os.Rename(m.src, m.dst); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) recycleSidecarsLocked(dir, name, where, by, deviceID string) {
	if name == "" || name == "." {
		return
	}
	for i := 1; i <= sidecarScanMax; i++ {
		p := filepath.Join(dir, SidecarName(name, i))
		if !fileExists(p) {
			continue
		}
		_ = s.moveToRecycleLocked(p, where, SidecarName(name, i), by, deviceID)
	}
}

func (s *Store) relocateSidecars(srcDir, dstDir, name string, keep int) {
	_ = keep
	if srcDir == dstDir || name == "" || name == "." {
		return
	}
	for i := 1; i <= sidecarScanMax; i++ {
		src := filepath.Join(srcDir, SidecarName(name, i))
		if !fileExists(src) {
			continue
		}
		if i > SidecarMaxIndex {
			_ = os.Remove(src)
			continue
		}
		dst := filepath.Join(dstDir, SidecarName(name, i))
		if fileExists(dst) {
			_ = os.Remove(src)
			continue
		}
		if err := os.Rename(src, dst); err != nil {
			_ = os.Remove(src)
		}
	}
	for i := SidecarMaxIndex + 1; i <= sidecarScanMax; i++ {
		_ = os.Remove(filepath.Join(dstDir, SidecarName(name, i)))
	}
}

func (s *Store) overwritePrepare(ref *FileRef, keep int) (bool, error) {
	if ref != nil && sidecarAtCap(filepath.Dir(ref.Path), ref.Name) {
		return false, sidecarLimitError(sidecarFolderLabel(ref.Category, ref.RelDir), ref.Name)
	}
	archived, err := s.ArchiveExisting(ref, keep)
	if err != nil {
		return false, err
	}
	if archived {
		if err := s.rotateSidecars(ref, keep); err != nil {
			return archived, err
		}
	}
	return archived, nil
}

// SidecarCapItem 已满 10 份（当前 + (1)～(9)）的文件。
type SidecarCapItem struct {
	ShareName   string `json:"shareName"`
	ProjectName string `json:"projectName"`
	Category    string `json:"category"`
	RelDir      string `json:"relDir"`
	Name        string `json:"name"`
	Folder      string `json:"folder"`
	OpenRel     string `json:"openRel"`
	Sidecars    int    `json:"sidecars"`
	Limit       int    `json:"limit"`
}

// ListSidecarCaps 扫描项目共享中已达旁路上限的文件。
func (s *Store) ListSidecarCaps() []SidecarCapItem {
	type job struct {
		share   *Share
		project *Project
	}
	s.mu.RLock()
	var jobs []job
	for _, sh := range s.cfg.Shares {
		if sh == nil || sh.IsScan() {
			continue
		}
		for _, p := range s.cfg.Projects {
			if p == nil || p.ShareID != sh.ID {
				continue
			}
			jobs = append(jobs, job{share: sh, project: p})
		}
	}
	s.mu.RUnlock()

	out := []SidecarCapItem{}
	for _, j := range jobs {
		root := filepath.Join(s.root, j.share.Dir, j.project.Dir)
		_ = filepath.WalkDir(root, func(fp string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if fp == root {
					return nil
				}
				if name == SysDir || name == RootVersionDir {
					return filepath.SkipDir
				}
				return nil
			}
			if name == ActivityLogName || name == SysDir || name == RootVersionDir {
				return nil
			}
			if _, _, ok := ParseSidecar(name); ok {
				return nil
			}
			dir := filepath.Dir(fp)
			if !sidecarAtCap(dir, name) {
				return nil
			}
			walkRel, e := filepath.Rel(root, fp)
			if e != nil {
				return nil
			}
			walkRel = filepath.ToSlash(walkRel)
			parent, fileName := splitNamePath(walkRel)
			category, relDir := "", ""
			if parent != "" {
				segs := strings.Split(parent, "/")
				category = segs[0]
				if len(segs) > 1 {
					relDir = strings.Join(segs[1:], "/")
				}
			}
			openRel := filepath.ToSlash(filepath.Join(j.share.Dir, j.project.Dir, category, filepath.FromSlash(relDir)))
			openRel = strings.Trim(openRel, "/")
			n := 0
			for i := 1; i <= SidecarMaxIndex; i++ {
				if fileExists(filepath.Join(dir, SidecarName(name, i))) {
					n++
				}
			}
			out = append(out, SidecarCapItem{
				ShareName:   j.share.Name,
				ProjectName: j.project.Name,
				Category:    category,
				RelDir:      relDir,
				Name:        fileName,
				Folder:      sidecarFolderLabel(category, relDir),
				OpenRel:     openRel,
				Sidecars:    n,
				Limit:       SidecarMaxIndex,
			})
			return nil
		})
	}
	return out
}
