package drivesync

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ScanLocal 扫同步树，跳过垃圾文件与 `.xt-` 前缀。
// 单个文件 Info/哈希失败记入 unreadable；子目录 walk 失败则整轮返回错误。
func ScanLocal(root string, hashCache map[string]localStat) ([]LocalFile, map[string]localStat, map[string]bool, error) {
	unreadable := map[string]bool{}
	if root == "" {
		return nil, hashCache, unreadable, nil
	}
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return nil, hashCache, unreadable, err
	}
	if hashCache == nil {
		hashCache = map[string]localStat{}
	}
	next := map[string]localStat{}
	var out []LocalFile
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if d != nil && !d.IsDir() {
				markUnreadable(root, p, unreadable)
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			if p != root && (IsJunk(d.Name()) || strings.HasPrefix(d.Name(), ".xt-")) {
				return filepath.SkipDir
			}
			return nil
		}
		if IsJunk(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
		if rel == "" || strings.HasPrefix(rel, ".xt-") {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			unreadable[rel] = true
			return nil
		}
		hash := ""
		if e, ok := hashCache[rel]; ok && e.Size == fi.Size() && e.MTime == fi.ModTime().UnixNano() {
			hash = e.Hash
		}
		if hash == "" {
			h, err := shaFile(p)
			if err != nil {
				unreadable[rel] = true
				return nil
			}
			hash = h
		}
		next[rel] = localStat{Size: fi.Size(), MTime: fi.ModTime().UnixNano(), Hash: hash}
		out = append(out, LocalFile{Path: rel, Hash: hash, Size: fi.Size()})
		return nil
	})
	return out, next, unreadable, err
}

func markUnreadable(root, p string, unreadable map[string]bool) {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return
	}
	rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
	if rel == "" || strings.HasPrefix(rel, ".xt-") || IsJunk(rel) {
		return
	}
	unreadable[rel] = true
}

// EnsureRemoteDirs 把远端目录建到本机同步树，不把文件夹当文件下载。
func EnsureRemoteDirs(root string, rels []string) error {
	if root == "" {
		return nil
	}
	for _, rel := range rels {
		rel = normPath(rel)
		if rel == "" || IsJunk(rel) {
			continue
		}
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o755); err != nil {
			return err
		}
	}
	return nil
}

type localStat struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
	Hash  string `json:"hash"`
}

func shaFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FindOfficeLockTargets 根据目录里的 ~$ 文件找出可能正在被资源管理器打开的正文。
func FindOfficeLockTargets(root string) []string {
	if root == "" {
		return nil
	}
	var locks []string
	var files []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return nil
		}
		rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
		base := d.Name()
		if strings.HasPrefix(base, "~$") && IsOffice(base) {
			locks = append(locks, rel)
			return nil
		}
		if IsOffice(base) && !IsJunk(base) {
			files = append(files, rel)
		}
		return nil
	})
	var out []string
	seen := map[string]bool{}
	for _, lk := range locks {
		dir := relDir(lk)
		base := filepath.Base(lk)
		for _, f := range files {
			if relDir(f) != dir {
				continue
			}
			if MatchOfficeLock(base, filepath.Base(f)) && !seen[f] {
				out = append(out, f)
				seen[f] = true
			}
		}
	}
	return out
}

func relDir(rel string) string {
	d := filepath.ToSlash(filepath.Dir(rel))
	if d == "." {
		return ""
	}
	return d
}
