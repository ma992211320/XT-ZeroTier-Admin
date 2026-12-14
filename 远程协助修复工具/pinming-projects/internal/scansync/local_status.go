package scansync

import (
	"errors"
	"os"
	"path/filepath"
)

// LocalFilePath returns an existing regular file at the configured sync destination.
// Files retained after synchronization is stopped remain accessible.
func (c Config) LocalFilePath(rel string) string {
	path, err := FolderPath(rel)
	if err != nil || path == "" {
		return ""
	}
	dir, err := c.localDir()
	if err != nil {
		return ""
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	if err := ensureDirectory(root, parentPath(path), false); err != nil {
		return ""
	}
	localPath := filepath.FromSlash(path)
	if info, err := localFile(root, localPath); err != nil || info == nil {
		return ""
	}
	return filepath.Join(dir, localPath)
}

// LocalFileStatus reports presence on disk independently of the sync rules.
func (c Config) LocalFileStatus(paths []string) map[string]string {
	status := make(map[string]string, len(paths))
	if len(paths) == 0 {
		return status
	}
	if c.LocalDir == "" {
		for _, path := range paths {
			status[path] = "unset"
		}
		return status
	}
	for _, path := range paths {
		status[path] = "unavailable"
	}
	dir, err := c.localDir()
	if err != nil {
		return status
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return status
	}
	defer root.Close()
	parents := make(map[string]error)
	for _, raw := range paths {
		path, err := FolderPath(raw)
		if err != nil || path == "" {
			continue
		}
		parent := parentPath(path)
		parentErr, checked := parents[parent]
		if !checked {
			parentErr = ensureDirectory(root, parent, false)
			parents[parent] = parentErr
		}
		if errors.Is(parentErr, os.ErrNotExist) {
			status[raw] = "missing"
		}
		if parentErr != nil {
			continue
		}
		info, err := localFile(root, filepath.FromSlash(path))
		if err == nil {
			if info == nil {
				status[raw] = "missing"
			} else {
				status[raw] = "local"
			}
		}
	}
	return status
}
