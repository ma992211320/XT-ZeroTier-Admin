package store

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	scanCountTTL      = time.Minute
	maxScanCountCache = 256
)

type scanCountKey struct {
	shareID string
	path    string
}

type scanCountEntry struct {
	value   int
	expires time.Time
}

type scanCountCache struct {
	mu       sync.Mutex
	entries  map[scanCountKey]scanCountEntry
	revision uint64
	walk     chan struct{}
}

func (c *scanCountCache) invalidate(shareID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revision++
	for key := range c.entries {
		if key.shareID == shareID {
			delete(c.entries, key)
		}
	}
}

func (c *scanCountCache) lookup(key scanCountKey) scanCountEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *scanCountCache) currentRevision() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revision
}

func (c *scanCountCache) save(key scanCountKey, count int, revision uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revision != revision {
		return // 统计过程中修改过共享，后续请求按新目录状态重新统计。
	}
	if c.entries == nil {
		c.entries = make(map[scanCountKey]scanCountEntry)
	}
	now := time.Now()
	for k, entry := range c.entries {
		if !now.Before(entry.expires) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) >= maxScanCountCache {
		for old := range c.entries {
			delete(c.entries, old)
			break
		}
	}
	c.entries[key] = scanCountEntry{value: count, expires: now.Add(scanCountTTL)}
}

// CountScanFolder 按需统计可见文件，并复用该目录近期的统计值。
func (s *Store) CountScanFolder(ctx context.Context, shareID, rel string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	_, full, err := s.scanCountPaths(shareID, rel)
	if err != nil {
		return 0, err
	}
	key := scanCountKey{shareID: shareID, path: full}
	entry := s.scanCounts.lookup(key)
	if time.Now().Before(entry.expires) {
		return entry.value, nil
	}

	// 同一储存端只执行一次递归统计。排队请求可随客户端离开而取消。
	select {
	case s.scanCounts.walk <- struct{}{}:
		defer func() { <-s.scanCounts.walk }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	// 统计可能排队，进入后重新解析绑定路径，并记录这一轮的缓存状态。
	revision := s.scanCounts.currentRevision()
	base, full, err := s.scanCountPaths(shareID, rel)
	if err != nil {
		return 0, err
	}
	key.path = full
	entry = s.scanCounts.lookup(key)
	if time.Now().Before(entry.expires) {
		return entry.value, nil
	}
	count, err := readScanFolderCount(ctx, base, full)
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.scanCounts.save(key, count, revision)
	return count, nil
}

func (s *Store) scanCountPaths(shareID, rel string) (base, full string, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		return "", "", err
	}
	full, _, err = s.scanJoinLocked(sh, rel)
	return sh.ExternalPath, full, err
}

func readScanFolderCount(ctx context.Context, base, full string) (int, error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return 0, ErrScanPath
	}
	defer root.Close()
	rel, err := filepath.Rel(base, full)
	if err != nil {
		return 0, ErrScanPath
	}
	dir, err := root.OpenRoot(rel)
	if err != nil {
		return 0, ErrScanPath
	}
	defer dir.Close()
	return walkScanFileCount(ctx, ".", func(fn fs.WalkDirFunc) error {
		return fs.WalkDir(dir.FS(), ".", fn)
	}, true)
}
