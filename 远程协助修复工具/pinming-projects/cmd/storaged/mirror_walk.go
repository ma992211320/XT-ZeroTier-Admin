package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/cloudio"
	"pinming-projects/internal/store"
)

const mirrorSafetyInterval = 24 * time.Hour
const mirrorFallbackInterval = 5 * time.Minute

type mirrorWalk struct {
	ctx             context.Context
	tx              *sql.Tx
	putFile, putDir *sql.Stmt
	root            *os.Root
	absolute        string
	categories      map[string]bool
	gen             int64
	count           int
	report          func(int)
	completeIDs     bool
}

func (w *mirrorWalk) directoryID(rel string, f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	id, ok := mirrorDirectoryID(f, st)
	if !ok {
		w.completeIDs = false
	}
	_, err = w.putDir.ExecContext(w.ctx, rel, strconv.FormatUint(id, 10), w.gen)
	return err
}

// Mirror the same visible project data as the local explorer. Only the
// project-root activity log is generated; a user may keep a similarly named
// business document in another directory.
func mirrorInternalPath(k string) bool {
	if !fs.ValidPath(k) || k == "." || strings.EqualFold(k, store.ActivityLogName) {
		return true
	}
	for _, part := range strings.Split(k, "/") {
		if part == store.SysDir || part == store.RootVersionDir || store.IsCopyTemp(part) {
			return true
		}
	}
	return false
}
func mirrorVisible(root *os.Root, k string) (bool, error) {
	name := path.Base(k)
	if mirrorInternalPath(k) {
		return false, nil
	}
	if base, _, ok := store.ParseSidecar(name); ok {
		st, err := root.Lstat(filepath.FromSlash(path.Join(path.Dir(k), base)))
		if err == nil {
			return !st.Mode().IsRegular(), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return true, nil
}

func (w *mirrorWalk) file(k string) error {
	if err := cloudio.Yield(w.ctx); err != nil {
		return err
	}
	ok, err := mirrorVisible(w.root, k)
	if err != nil || !ok {
		return err
	}
	f, err := w.root.Open(filepath.FromSlash(k))
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("文件类型已改变：%s", k)
	}
	stamp, _ := fastScanFileStamp(f, st)
	_, err = w.putFile.ExecContext(w.ctx, k, st.Size(), st.ModTime().UnixNano(), stamp.ID, w.gen)
	if err != nil {
		return err
	}
	w.count++
	if w.count%32 == 0 {
		w.report(w.count)
		return cloudio.Wait(w.ctx, 0)
	}
	return nil
}

func (w *mirrorWalk) tree(k string) error {
	if err := cloudio.Wait(w.ctx, 0); err != nil {
		return err
	}
	f, err := w.root.Open(filepath.FromSlash(k))
	if err != nil {
		return err
	}
	defer f.Close()
	if err = w.directoryID(k, f); err != nil {
		return err
	}
	for {
		items, readErr := f.ReadDir(128)
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		for _, d := range items {
			name := d.Name()
			child := path.Join(k, name)
			if mirrorInternalPath(child) {
				continue
			}
			if d.Type()&os.ModeSymlink != 0 {
				continue
			}
			if d.IsDir() {
				if err = w.tree(child); err != nil {
					return err
				}
			} else if d.Type().IsRegular() {
				if err = w.file(child); err != nil {
					return err
				}
			}
		}
		if readErr == io.EOF {
			return nil
		}
	}
}

// Remove only an exact relative path and its descendants (not siblings with a
// similar prefix). Keys are validated UTF-8 paths with '/' separators.
func (w *mirrorWalk) remove(k string) error {
	for _, table := range []string{"local", "dirs"} {
		if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM "+table+" WHERE path=? OR (path>=? AND path<?)", k, k+"/", k+"0"); err != nil {
			return err
		}
	}
	return nil
}

func (w *mirrorWalk) reconcilePath(k string) error {
	if !fs.ValidPath(k) || k == "." {
		return errors.New("无效的项目变动路径")
	}
	category, _, _ := strings.Cut(k, "/")
	if mirrorInternalPath(k) {
		return w.remove(k)
	}
	st, err := w.root.Lstat(filepath.FromSlash(k))
	if errors.Is(err, os.ErrNotExist) {
		if k == category && w.categories[category] {
			return fmt.Errorf("已登记分类目录暂不可读：%s: %w", category, err)
		}
		return w.remove(k)
	}
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 || path.Base(k) == store.SysDir || path.Base(k) == store.RootVersionDir {
		return w.remove(k)
	}
	if st.IsDir() {
		// Reconcile moved-in subtrees, retaining digests for already indexed
		// files with a matching change stamp. The range sweep commits only
		// when the entire directory was successfully read.
		if _, err = w.tx.ExecContext(w.ctx, "DELETE FROM local WHERE path=?", k); err != nil {
			return err
		}
		if err = w.tree(k); err != nil {
			return err
		}
		for _, table := range []string{"local", "dirs"} {
			if _, err = w.tx.ExecContext(w.ctx, "DELETE FROM "+table+" WHERE path>=? AND path<? AND observed<>?", k+"/", k+"0", w.gen); err != nil {
				return err
			}
		}
		return nil
	}
	if !st.Mode().IsRegular() {
		return w.remove(k)
	}
	visible, err := mirrorVisible(w.root, k)
	if err != nil {
		return err
	}
	if !visible {
		return w.remove(k)
	}
	// If a directory turned into a file remove its former children.
	for _, table := range []string{"local", "dirs"} {
		if _, err = w.tx.ExecContext(w.ctx, "DELETE FROM "+table+" WHERE path>=? AND path<?", k+"/", k+"0"); err != nil {
			return err
		}
	}
	if _, err = w.tx.ExecContext(w.ctx, "DELETE FROM dirs WHERE path=?", k); err != nil {
		return err
	}
	return w.file(k)
}

func (w *mirrorWalk) full(categories []string) error {
	for _, cat := range categories {
		if !fs.ValidPath(cat) || cat == "." || strings.ContainsAny(cat, "/\\") {
			return errors.New("无效的项目分类")
		}
		st, err := w.root.Lstat(cat)
		if err != nil {
			return fmt.Errorf("已登记分类目录暂不可读：%s: %w", cat, err)
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("无法核验分类目录：%s", cat)
		}
	}
	if err := w.tree("."); err != nil {
		return err
	}
	for _, table := range []string{"local", "dirs"} {
		if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM "+table+" WHERE observed<>?", w.gen); err != nil {
			return err
		}
	}
	return nil
}

func mirrorRootID(r *os.Root) (string, error) {
	f, err := r.Open(".")
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if stamp, ok := fastScanFileStamp(f, st); ok {
		parts := strings.Split(stamp.ID, ":")
		if runtime.GOOS == "linux" && len(parts) == 4 {
			return parts[0] + ":" + parts[1], nil
		}
		if runtime.GOOS == "windows" && len(parts) == 4 {
			return strings.Join(parts[:3], ":"), nil
		}
	}
	id, ok := mirrorDirectoryID(f, st)
	if !ok {
		return "", nil
	}
	return strconv.FormatUint(id, 10), nil
}

func mirrorObserve(ctx context.Context, db *sql.DB, r *os.Root, abs string, cats []string, force bool, report func(int)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rootID, err := mirrorRootID(r)
	if err != nil {
		return err
	}
	conf, _ := json.Marshal([]any{"project-root-v1", abs, rootID, cats})
	binding, err := mirrorMeta(ctx, tx, "binding")
	if err != nil {
		return err
	}
	cursor, err := mirrorMeta(ctx, tx, "journal")
	if err != nil {
		return err
	}
	at, err := mirrorMeta(ctx, tx, "full")
	if err != nil {
		return err
	}
	last, _ := strconv.ParseInt(at, 10, 64)
	now := time.Now()
	w := &mirrorWalk{ctx: ctx, tx: tx, root: r, absolute: abs, categories: make(map[string]bool), gen: now.UnixNano(), report: report, completeIDs: true}
	w.putDir, err = tx.PrepareContext(ctx, `INSERT INTO dirs(path,fileid,observed) VALUES(?,?,?) ON CONFLICT(path) DO UPDATE SET fileid=excluded.fileid,observed=excluded.observed`)
	if err != nil {
		return err
	}
	defer w.putDir.Close()
	w.putFile, err = tx.PrepareContext(ctx, `
INSERT INTO local(path,size,mtime,stamp,observed) VALUES(?,?,?,?,?)
ON CONFLICT(path) DO UPDATE SET
 sha=CASE WHEN excluded.stamp<>'' AND local.stamp=excluded.stamp AND local.size=excluded.size AND local.mtime=excluded.mtime THEN local.sha ELSE '' END,
 size=excluded.size,mtime=excluded.mtime,stamp=excluded.stamp,observed=excluded.observed`)
	if err != nil {
		return err
	}
	defer w.putFile.Close()
	for _, cat := range cats {
		w.categories[cat] = true
	}
	full := force || binding != string(conf) || now.Sub(time.Unix(last, 0)) >= mirrorSafetyInterval
	if full {
		cursor = ""
	}
	if _, err = tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS dirty(path TEXT PRIMARY KEY); DELETE FROM dirty"); err != nil {
		return err
	}
	queue := func(k string) error {
		_, e := tx.ExecContext(ctx, "INSERT OR IGNORE INTO dirty VALUES(?)", k)
		return e
	}
	caseConflict := false
	if _, err = tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS mirror_names(fold TEXT PRIMARY KEY,path TEXT NOT NULL);DELETE FROM mirror_names"); err != nil {
		return err
	}
	next, continuous, journalErr := mirrorJournalChanges(abs, cursor, func(parent, id uint64, name string, isDir bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "/\\") {
			return errors.New("无效日志路径")
		}
		var dir string
		err := tx.QueryRowContext(ctx, "SELECT path FROM dirs WHERE fileid=? LIMIT 1", strconv.FormatUint(parent, 10)).Scan(&dir)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} // the journal covers the entire volume
		if err != nil {
			return err
		}
		k := path.Join(dir, name)
		if mirrorInternalPath(k) {
			return nil
		}
		if runtime.GOOS == "windows" {
			key := strings.ToLower(k)
			_, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO mirror_names VALUES(?,?)", key, k)
			if err != nil {
				return err
			}
			var seen string
			if err = tx.QueryRowContext(ctx, "SELECT path FROM mirror_names WHERE fold=?", key).Scan(&seen); err != nil {
				return err
			}
			if seen != k {
				caseConflict = true
			}
			// These names may arrive in different journal polls.
			if !caseConflict {
				var prior string
				err = tx.QueryRowContext(ctx, "SELECT path FROM local WHERE path=? COLLATE NOCASE AND path<>? LIMIT 1", k, k).Scan(&prior)
				if err == nil {
					caseConflict = true
				} else if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			}
		}
		if err = queue(k); err != nil {
			return err
		}
		if !isDir {
			// Base files determine which historical sidecar names are visible.
			for n := 1; n <= store.SidecarMaxIndex; n++ {
				if err = queue(path.Join(dir, store.SidecarName(name, n))); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	if journalErr != nil {
		continuous = false
		next = ""
	}
	if caseConflict {
		full = true
	}
	if !full && !continuous {
		// Without a reliable journal (FAT, network disks, permission denied)
		// probe immediately after restart, then at a bounded interval.
		if cursor == "" && next == "" && now.Sub(time.Unix(last, 0)) < mirrorFallbackInterval {
			return tx.Commit()
		}
		full = true
	}
	if full {
		if err = w.full(cats); err != nil {
			return err
		}
		if err = setMirrorMeta(ctx, tx, "full", strconv.FormatInt(now.Unix(), 10)); err != nil {
			return err
		}
		identity := abs + "\x00" + rootID
		prior, err := mirrorMeta(ctx, tx, "identity")
		if err != nil {
			return err
		}
		if prior != "" && prior != identity {
			if err = setMirrorMeta(ctx, tx, "protect_rebind", "1"); err != nil {
				return err
			}
		}
		if err = setMirrorMeta(ctx, tx, "identity", identity); err != nil {
			return err
		}
		if binding != string(conf) {
			if !strings.HasPrefix(binding, `["project-root-v1",`) {
				// A category-only binary may have written the shared cache.
				if err = setMirrorMeta(ctx, tx, "remote", ""); err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, "CREATE TEMP TABLE IF NOT EXISTS wanted_categories(name TEXT PRIMARY KEY);DELETE FROM wanted_categories"); err != nil {
				return err
			}
			for _, cat := range cats {
				if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO wanted_categories VALUES(?)", cat); err != nil {
					return err
				}
			}
			// Moving an existing directory into/out of the list of registered
			// categories changes its public cloud target even if its bytes did not change.
			if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO pending SELECT r.path FROM remote r JOIN remote_targets rt ON rt.path=r.path AND rt.id=r.id
              WHERE rt.category<>COALESCE((SELECT name FROM wanted_categories WHERE name=substr(r.path,1,instr(r.path,'/')-1)),'')`); err != nil {
				return err
			}
		}
		if err = setMirrorMeta(ctx, tx, "binding", string(conf)); err != nil {
			return err
		}
	} else {
		after := ""
		for {
			var k string
			err = tx.QueryRowContext(ctx, "SELECT path FROM dirty WHERE path>? ORDER BY path LIMIT 1", after).Scan(&k)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			if err = w.reconcilePath(k); err != nil {
				return err
			}
			after = k
		}
	}
	if !w.completeIDs {
		next = ""
	}
	if err = setMirrorMeta(ctx, tx, "journal", next); err != nil {
		return err
	}
	return tx.Commit()
}
