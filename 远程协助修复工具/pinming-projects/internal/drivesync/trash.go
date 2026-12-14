package drivesync

import (
	"os"
	"path/filepath"
	"time"
)

const (
	trashDirName = ".xt-trash"
	trashKeep    = 30 * 24 * time.Hour
)

// TrashMove 把本机同步文件移入 <root>/.xt-trash/<日期>/<相对路径>，不直接删除。
// 目标已存在则在文件名后追加时间戳。源文件已不存在视为成功。
func TrashMove(root, rel string) error {
	if root == "" {
		return os.ErrInvalid
	}
	rel = normPath(rel)
	if rel == "" {
		return os.ErrInvalid
	}
	src := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(src); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	day := time.Now().Format("2006-01-02")
	dest := filepath.Join(root, trashDirName, day, filepath.FromSlash(rel))
	if _, err := os.Lstat(dest); err == nil {
		dest = dest + "." + time.Now().Format("150405")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.Rename(src, dest)
}

// PurgeOldTrash 删除同步目录下超过 30 天的 .xt-trash 日期子目录。
func PurgeOldTrash(root string) {
	if root == "" {
		return
	}
	base := filepath.Join(root, trashDirName)
	ents, err := os.ReadDir(base)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-trashKeep).Truncate(24 * time.Hour)
	for _, ent := range ents {
		if !ent.IsDir() {
			continue
		}
		drop := false
		if t, err := time.ParseInLocation("2006-01-02", ent.Name(), time.Local); err == nil {
			drop = t.Before(cutoff)
		} else if info, err := ent.Info(); err == nil {
			drop = info.ModTime().Before(cutoff)
		}
		if drop {
			_ = os.RemoveAll(filepath.Join(base, ent.Name()))
		}
	}
}
