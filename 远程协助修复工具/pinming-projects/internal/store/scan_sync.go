package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const maxScanSyncList = 250_000

// ScanSyncEntry describes an entry below a scan share without allocating desktop API fields.
type ScanSyncEntry struct {
	Path, Name string
	IsDir      bool
	Size       int64
	ModTime    time.Time
}

// ListScanSyncMetadata returns one complete directory or an error; a partial listing
// would incorrectly make unreadable files look deleted.
func (s *Store) ListScanSyncMetadata(ctx context.Context, shareID, rel string) ([]ScanEntry, string, error) {
	out := []ScanEntry{}
	binding, err := s.VisitScanSyncMetadata(ctx, shareID, rel, "", func(e ScanSyncEntry) error {
		out = append(out, ScanEntry{
			ID: EncodeScanID(shareID, e.Path), Name: e.Name, IsDir: e.IsDir, Size: e.Size,
			ModTime: e.ModTime.UTC().Format(time.RFC3339Nano),
		})
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return out, binding, nil
}

// VisitScanSyncMetadata enumerates one directory in batches. A nonempty expectedBinding
// pins it to the same scan root as prior visits. Discard partial results on error.
func (s *Store) VisitScanSyncMetadata(ctx context.Context, shareID, rel, expectedBinding string, visit func(ScanSyncEntry) error) (string, error) {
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
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", ErrScanPath
	}
	root, err := os.OpenRoot(physical)
	if err != nil {
		return "", ErrScanPath
	}
	defer root.Close()
	rootDir, err := root.Open(".")
	if err != nil {
		return "", ErrScanPath
	}
	defer rootDir.Close()
	identity, err := scanSyncDirIdentity(rootDir)
	if err != nil {
		return "", ErrScanPath
	}
	key := sha256.Sum256([]byte(shareID + "\x00" + filepath.Clean(base) + "\x00" + physical + "\x00" + identity))
	binding := fmt.Sprintf("%x", key)
	if expectedBinding != "" && expectedBinding != binding {
		return "", errors.New("扫描目录绑定发生变化")
	}
	subdir := joinScanRel(parts)
	dir := rootDir
	if subdir != "" {
		dir, err = root.Open(filepath.FromSlash(subdir))
		if err != nil {
			return "", ErrScanPath
		}
		defer dir.Close()
	}
	count := 0
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		entries, readErr := dir.ReadDir(512)
		if readErr != nil && readErr != io.EOF {
			return "", ErrScanPath
		}
		count += len(entries)
		if count > maxScanSyncList {
			return "", ErrScanTooMany
		}
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			name := e.Name()
			clean, err := SanitizeName(name)
			if err != nil || clean != name || IsScanTempName(name) {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				return "", fmt.Errorf("无法读取扫描条目「%s」，请稍后重试", name)
			}
			if !fi.IsDir() && !fi.Mode().IsRegular() {
				continue
			}
			child := name
			if subdir != "" {
				child = subdir + "/" + name
			}
			item := ScanSyncEntry{Path: child, Name: name, IsDir: fi.IsDir(), ModTime: fi.ModTime()}
			if !item.IsDir {
				item.Size = fi.Size()
			}
			if err := visit(item); err != nil {
				return "", err
			}
		}
		if readErr == io.EOF {
			break
		}
	}
	return binding, nil
}
