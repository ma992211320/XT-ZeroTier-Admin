package scansync

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Source provides a complete snapshot of selected folders and streams files.
// An older storage server may provide updates without verifying absences.
type Source interface {
	Snapshot(context.Context, Config) (Snapshot, error)
	OpenDownload(context.Context, string) (io.ReadCloser, int64, error)
}

type Entry struct {
	SHA256     string
	Path       string
	ID         string
	ModifiedAt string
	Size       int64
}

type Snapshot struct {
	Binding      string
	Files        []Entry
	Dirs         []string
	AllowDeletes bool
}

type Result struct {
	Downloaded   int
	Removed      int
	Conflicts    int
	AllowDeletes bool
}

// ErrSourceUnavailable signals that retrying other downloads on the same
// connection would fail too.
var ErrSourceUnavailable = errors.New("暂时无法连接储存端")

var errLocalConflict = errors.New("已保留本机文件或文件夹")

type runState struct {
	Result
	firstErr error
}

func (s *runState) recordError(err error) {
	if errors.Is(err, errLocalConflict) {
		s.Conflicts++
		return
	}
	if s.firstErr == nil {
		s.firstErr = err
	}
}

// Run mirrors the selected files and folders once. Callers serialize runs for each
// manifest and use cancellation when closing the connection or changing rules.
func Run(ctx context.Context, source Source, cfg Config, manifestPath string) (Result, error) {
	cfg, err := cfg.normalized()
	if err != nil {
		return Result{}, err
	}
	if !cfg.ShouldVisit("") {
		return Result{}, nil
	}
	localDir, err := cfg.localDir()
	if err != nil {
		return Result{}, err
	}
	root, err := os.OpenRoot(localDir)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	snapshot, err := source.Snapshot(ctx, cfg)
	if err != nil {
		return Result{}, err
	}
	remote, dirs, err := validateSnapshot(cfg, snapshot)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	db, err := openManifest(manifestPath, localDir)
	if err != nil {
		return Result{}, fmt.Errorf("打开本机同步记录：%w", err)
	}
	defer db.Close()
	if err := bindSource(db, snapshot.Binding); err != nil {
		return Result{}, err
	}
	if err := recoverPending(ctx, db, root); err != nil {
		return Result{}, fmt.Errorf("恢复上次未完成的下载：%w", err)
	}
	files, err := loadFiles(db)
	if err != nil {
		return Result{}, fmt.Errorf("读取本机同步记录：%w", err)
	}
	state := runState{Result: Result{AllowDeletes: snapshot.AllowDeletes && snapshot.Binding != ""}}
	if state.AllowDeletes {
		if err := mirrorDeletions(ctx, cfg, root, db, files, remote, &state); err != nil {
			return state.Result, err
		}
	}
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return state.Result, err
		}
		if err := ensureDirectory(root, dir, true); err != nil {
			if isDiskFull(err) {
				return state.Result, fmt.Errorf("本机同步磁盘空间不足：%w", err)
			}
			state.recordError(fmt.Errorf("%s：%w", dir, err))
		}
	}
	for _, entry := range remote {
		if err := ctx.Err(); err != nil {
			return state.Result, err
		}
		old, tracked := files[pathKey(entry.Path)]
		changed, err := applyFile(ctx, db, root, source, entry, old, tracked)
		var databaseErr manifestError
		if errors.As(err, &databaseErr) {
			return state.Result, fmt.Errorf("保存本机同步记录：%w", databaseErr)
		}
		if err != nil {
			if errors.Is(err, ErrSourceUnavailable) {
				return state.Result, err
			}
			if isDiskFull(err) {
				return state.Result, fmt.Errorf("本机同步磁盘空间不足：%w", err)
			}
			state.recordError(fmt.Errorf("%s：%w", entry.Path, err))
		}
		if changed {
			state.Downloaded++
		}
	}
	if err := ctx.Err(); err != nil {
		return state.Result, err
	}
	return state.Result, state.firstErr
}

func validateSnapshot(cfg Config, snapshot Snapshot) (map[string]Entry, []string, error) {
	remote := make(map[string]Entry, len(snapshot.Files))
	all := make(map[string]string, len(snapshot.Dirs)+len(snapshot.Files))
	for _, entry := range snapshot.Files {
		validated, err := FolderPath(entry.Path)
		if err != nil || validated == "" || validated != entry.Path || entry.ID == "" || entry.Size < 0 {
			return nil, nil, fmt.Errorf("储存端返回无效的同步文件信息：%s", entry.Path)
		}
		if !cfg.FileEnabled(validated) {
			continue
		}
		key := pathKey(validated)
		if _, exists := all[key]; exists {
			return nil, nil, fmt.Errorf("储存端存在同名文件或文件夹：%s", validated)
		}
		all[key] = validated
		remote[key] = entry
	}
	var dirs []string
	for _, dir := range snapshot.Dirs {
		validated, err := FolderPath(dir)
		if err != nil || validated != dir {
			return nil, nil, fmt.Errorf("储存端返回无效的同步目录信息：%s", dir)
		}
		if dir == "" || !cfg.Enabled(dir) {
			continue
		}
		key := pathKey(dir)
		if _, exists := all[key]; exists {
			return nil, nil, fmt.Errorf("储存端存在同名文件或文件夹：%s", dir)
		}
		all[key] = dir
		dirs = append(dirs, dir)
	}
	// Reject a file that appears again as an ancestor, even when the listing
	// omitted directory entries. Do not apply deletions from an inconsistent view.
	for _, rel := range all {
		for ancestor := parentPath(rel); ancestor != ""; ancestor = parentPath(ancestor) {
			if spelling, ok := all[pathKey(ancestor)]; ok && spelling != ancestor {
				return nil, nil, fmt.Errorf("储存端存在大小写不同的同名路径：%s", ancestor)
			}
			if _, ok := remote[pathKey(ancestor)]; ok {
				return nil, nil, fmt.Errorf("储存端将同一路径作为文件和文件夹：%s", ancestor)
			}
		}
	}
	slices.Sort(dirs)
	return remote, dirs, nil
}

func mirrorDeletions(ctx context.Context, cfg Config, root *os.Root, db *sql.DB, local map[string]fileRecord, remote map[string]Entry, state *runState) error {
	for key, old := range local {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, ok := remote[key]; ok || !cfg.FileEnabled(old.path) {
			continue
		}
		if !cfg.KeepDeleted {
			removed, err := removeTracked(ctx, root, old)
			if err != nil {
				state.recordError(fmt.Errorf("%s：%w", old.path, err))
				continue
			}
			if removed {
				state.Removed++
			}
		}
		if err := untrackFile(db, key); err != nil {
			return fmt.Errorf("保存本机同步记录：%w", err)
		}
		delete(local, key)
	}
	return nil
}

func ensureDirectory(root *os.Root, rel string, create bool) error {
	var dir string
	for part := range strings.SplitSeq(rel, "/") {
		if part == "" {
			continue
		}
		dir = filepath.Join(dir, part)
		info, err := root.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) && create {
			if err := root.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			info, err = root.Lstat(dir)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errLocalConflict
		}
	}
	return nil
}

func validFileRecord(file fileRecord) bool {
	rel, err := FolderPath(file.path)
	return err == nil && rel != "" && rel == file.path && file.size >= 0 && validHash(file.hash)
}

func validHash(hash string) bool {
	if len(hash) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}
