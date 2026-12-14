package scansync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type manifestError struct{ error }

func applyFile(ctx context.Context, db *sql.DB, root *os.Root, source Source, entry Entry, old fileRecord, tracked bool) (bool, error) {
	rel := entry.Path
	if tracked {
		rel = old.path
	}
	target := filepath.FromSlash(rel)
	local, err := localFile(root, target)
	if err != nil {
		return false, err
	}
	if local != nil && !tracked {
		return false, errLocalConflict
	}
	// A cloud snapshot may lag the direct connection. Protect a newer tracked local version.
	if local != nil && tracked && entry.SHA256 != "" && !strings.EqualFold(old.hash, entry.SHA256) {
		oldTime, e1 := time.Parse(time.RFC3339Nano, old.modifiedAt)
		newTime, e2 := time.Parse(time.RFC3339Nano, entry.ModifiedAt)
		if e1 == nil && e2 == nil && oldTime.After(newTime) {
			return false, nil
		}
	}
	if local != nil && old.size == entry.Size && old.modifiedAt == entry.ModifiedAt && (entry.SHA256 == "" || strings.EqualFold(old.hash, entry.SHA256)) {
		return false, nil
	}
	if err := ensureDirectory(root, parentPath(rel), true); err != nil {
		return false, err
	}
	if local != nil {
		local, err = verifyLocal(ctx, root, target, old, local)
		if err != nil {
			return false, err
		}
	}
	return downloadFile(ctx, db, root, source, entry, rel, local)
}

func localFile(root *os.Root, path string) (os.FileInfo, error) {
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errLocalConflict
	}
	return info, nil
}

func verifyLocal(ctx context.Context, root *os.Root, path string, record fileRecord, expected os.FileInfo) (os.FileInfo, error) {
	if expected.Size() != record.size {
		return nil, errLocalConflict
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !sameFileVersion(expected, opened) {
		return nil, errLocalConflict
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, file}); err != nil {
		return nil, err
	}
	current, err := localFile(root, path)
	if err != nil {
		return nil, err
	}
	if !sameFileVersion(opened, current) || hex.EncodeToString(hash.Sum(nil)) != record.hash {
		return nil, errLocalConflict
	}
	return current, nil
}

func sameFileVersion(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) &&
		a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func removeTracked(ctx context.Context, root *os.Root, old fileRecord) (bool, error) {
	if err := ensureDirectory(root, parentPath(old.path), false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	target := filepath.FromSlash(old.path)
	info, err := localFile(root, target)
	if info == nil || err != nil {
		return false, err
	}
	if _, err := verifyLocal(ctx, root, target, old, info); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := root.Remove(target); err != nil {
		return false, err
	}
	return true, nil
}

const stagingPrefix = ".xt-sync-"
const stagingSuffix = ".part"

func downloadFile(ctx context.Context, db *sql.DB, root *os.Root, source Source, entry Entry, rel string, previous os.FileInfo) (published bool, err error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return false, err
	}
	filename := stagingPrefix + hex.EncodeToString(random[:]) + stagingSuffix
	if dir := parentPath(rel); dir != "" {
		filename = dir + "/" + filename
	}
	pending := pendingFile{
		fileRecord: fileRecord{path: rel, size: entry.Size, modifiedAt: entry.ModifiedAt},
		temp:       filename, replacing: previous != nil,
	}
	if err := beginPending(db, pending); err != nil {
		return false, manifestError{err}
	}
	temp := filepath.FromSlash(pending.temp)
	target := filepath.FromSlash(rel)
	staged := false
	defer func() {
		if published {
			return // Recovery keeps the pending record if publication succeeded but commit failed.
		}
		if staged {
			if cleanupErr := removeTemp(root, temp); cleanupErr != nil {
				err = manifestError{errors.Join(err, cleanupErr)}
				return
			}
		}
		if discardErr := discardPending(db); discardErr != nil {
			err = manifestError{errors.Join(err, discardErr)}
		}
	}()
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	staged = true
	hash, err := stageContent(ctx, source, entry, file)
	if err != nil {
		return false, err
	}
	pending.hash = hash
	if err := savePendingHash(db, hash); err != nil {
		return false, manifestError{err}
	}
	if err := ensureDirectory(root, parentPath(rel), false); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if previous == nil {
		if err := publishNew(root, temp, target); err != nil {
			if errors.Is(err, os.ErrExist) {
				return false, errLocalConflict
			}
			return false, err
		}
	} else {
		current, err := localFile(root, target)
		if err != nil {
			return false, err
		}
		if !sameFileVersion(previous, current) {
			return false, errLocalConflict
		}
		if err := root.Rename(temp, target); err != nil {
			return false, err
		}
	}
	if err := removeTemp(root, temp); err != nil {
		return true, manifestError{err}
	}
	if err := commitPending(db, pending.fileRecord); err != nil {
		return true, manifestError{err}
	}
	return true, nil
}

func stageContent(ctx context.Context, source Source, entry Entry, file *os.File) (hash string, err error) {
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	body, length, err := source.OpenDownload(ctx, entry.ID)
	if err != nil {
		return "", err
	}
	defer body.Close()
	if length >= 0 && length != entry.Size {
		return "", fmt.Errorf("储存端文件已变化，稍后重试")
	}
	digest := sha256.New()
	capped := &io.LimitedReader{R: contextReader{ctx, body}, N: entry.Size}
	n, err := io.Copy(io.MultiWriter(file, digest), capped)
	if err != nil {
		return "", err
	}
	if n != entry.Size {
		return "", fmt.Errorf("下载不完整")
	}
	var extra [1]byte
	if _, err := io.ReadFull(capped.R, extra[:]); err != io.EOF {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("储存端文件已变化，稍后重试")
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(digest.Sum(nil))
	if entry.SHA256 != "" && !strings.EqualFold(sum, entry.SHA256) {
		return "", fmt.Errorf("云端扫描文件校验失败")
	}
	return sum, nil
}

func recoverPending(ctx context.Context, db *sql.DB, root *os.Root) error {
	pending, err := loadPending(db)
	if err != nil || pending.path == "" {
		return err
	}
	rel, err := FolderPath(pending.path)
	if err != nil || rel != pending.path || pending.size < 0 || (pending.hash != "" && !validHash(pending.hash)) || !validTemp(pending) {
		return fmt.Errorf("本机同步记录已损坏")
	}
	if err := ensureDirectory(root, parentPath(rel), false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return discardPending(db)
		}
		return err
	}
	target := filepath.FromSlash(pending.path)
	temp := filepath.FromSlash(pending.temp)
	info, err := localFile(root, temp)
	if err != nil {
		return err
	}
	needsCommit := false
	if pending.hash != "" {
		needsCommit, err = alreadyPublished(ctx, root, target, pending, info)
		if err != nil {
			return err
		}
	}
	if info != nil {
		if err := removeTemp(root, temp); err != nil {
			return err
		}
	}
	if needsCommit {
		return commitPending(db, pending.fileRecord)
	}
	return discardPending(db)
}

func alreadyPublished(ctx context.Context, root *os.Root, target string, pending pendingFile, temp os.FileInfo) (bool, error) {
	info, err := localFile(root, target)
	if errors.Is(err, errLocalConflict) {
		return false, nil
	}
	if info == nil || err != nil {
		return false, err
	}
	if temp != nil && (pending.replacing || !os.SameFile(temp, info)) {
		return false, nil
	}
	if _, err := verifyLocal(ctx, root, target, pending.fileRecord, info); err != nil {
		if errors.Is(err, errLocalConflict) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func validTemp(pending pendingFile) bool {
	if parentPath(pending.path) != parentPath(pending.temp) || strings.ContainsRune(pending.temp, '\\') {
		return false
	}
	name := filepath.Base(filepath.FromSlash(pending.temp))
	random, ok := strings.CutPrefix(name, stagingPrefix)
	if !ok {
		return false
	}
	random, ok = strings.CutSuffix(random, stagingSuffix)
	if !ok || len(random) != 32 {
		return false
	}
	_, err := hex.DecodeString(random)
	return err == nil
}

func removeTemp(root *os.Root, path string) error {
	err := root.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

type contextReader struct {
	ctx context.Context
	src io.Reader
}

func (r contextReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(buf)
}
