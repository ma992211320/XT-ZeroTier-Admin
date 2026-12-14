package store

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const maxScanSyncList = 250_000

// ListScanSyncMetadata 只列一层。同步端会根据缺失条目处理本地文件，因此读取
// 任何条目失败时整个清单都无效。浏览接口仍可跳过无法读取的条目。
func (s *Store) ListScanSyncMetadata(ctx context.Context, shareID, rel string) ([]ScanEntry, string, error) {
	s.mu.RLock()
	sh, err := s.shareByIDLocked(shareID)
	var base string
	var parts []string
	if err == nil {
		_, parts, err = s.scanJoinLocked(sh, rel)
		base = sh.ExternalPath
	}
	s.mu.RUnlock()
	if err != nil {
		return nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		return nil, "", ErrScanPath
	}
	root, err := os.OpenRoot(physical)
	if err != nil {
		return nil, "", ErrScanPath
	}
	defer root.Close()
	rootDir, err := root.Open(".")
	if err != nil {
		return nil, "", ErrScanPath
	}
	defer rootDir.Close()
	identity, err := scanSyncDirIdentity(rootDir)
	if err != nil {
		return nil, "", ErrScanPath
	}
	subdir := joinScanRel(parts)
	dir := rootDir
	if subdir != "" {
		dir, err = root.Open(filepath.FromSlash(subdir))
		if err != nil {
			return nil, "", ErrScanPath
		}
		defer dir.Close()
	}
	out := []ScanEntry{}
	count := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		entries, readErr := dir.ReadDir(512)
		if readErr != nil && readErr != io.EOF {
			return nil, "", ErrScanPath
		}
		count += len(entries)
		if count > maxScanSyncList {
			return nil, "", ErrScanTooMany
		}
		for _, e := range entries {
			name := e.Name()
			clean, err := SanitizeName(name)
			if err != nil || clean != name || IsScanTempName(name) {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				return nil, "", fmt.Errorf("无法读取扫描条目「%s」，请稍后重试", name)
			}
			if !fi.IsDir() && !fi.Mode().IsRegular() {
				continue
			}
			child := name
			if subdir != "" {
				child = subdir + "/" + name
			}
			item := ScanEntry{
				ID: EncodeScanID(shareID, child), Name: name, IsDir: fi.IsDir(), Size: fi.Size(),
				ModTime: fi.ModTime().UTC().Format(time.RFC3339Nano),
			}
			if item.IsDir {
				item.Size = 0
			}
			out = append(out, item)
		}
		if readErr == io.EOF {
			break
		}
	}
	key := sha256.Sum256([]byte(shareID + "\x00" + filepath.Clean(base) + "\x00" + physical + "\x00" + identity))
	return out, fmt.Sprintf("%x", key), nil
}
