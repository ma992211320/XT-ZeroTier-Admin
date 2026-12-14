package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/cloudio"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

const mirrorRemoteAuditInterval = 10 * time.Minute

// This lease only skips a costly remote digest during one quiet service session.
// Starting the service, failed work, local deltas and unconfirmed mutations
// require an immediate audit. The durable anchor itself never expires.
func (rt *Runtime) mirrorHeadDue(pid string, now time.Time) bool {
	rt.cloud.mu.Lock()
	defer rt.cloud.mu.Unlock()
	return now.Sub(rt.cloud.mirrorHeads[pid]) >= mirrorRemoteAuditInterval
}
func (rt *Runtime) mirrorHeadVerified(pid string, at time.Time) {
	rt.cloud.mu.Lock()
	defer rt.cloud.mu.Unlock()
	if rt.cloud.mirrorHeads == nil {
		rt.cloud.mirrorHeads = make(map[string]time.Time)
	}
	if at.IsZero() {
		delete(rt.cloud.mirrorHeads, pid)
	} else {
		rt.cloud.mirrorHeads[pid] = at
	}
}

func (rt *Runtime) cloudMirrorMaybe(api *pmcloud.Storage, retain []string) {
	if len(retain) == 0 {
		return
	}
	c := &rt.cloud
	if !c.mirrorMu.TryLock() {
		return
	}
	defer c.mirrorMu.Unlock()
	if time.Since(c.mirrorAt) < cloudMirrorEvery {
		return
	}
	defer func() { c.mirrorAt = time.Now() }()
	defer scanBackground()()
	ctx, cancel := context.WithCancel(rt.mirrorContext(context.Background()))
	defer cancel()
	go func() {
		select {
		case <-rt.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	legacy, err := rt.openMirrorLegacy(ctx)
	if err != nil {
		log.Printf("旧版云端续传记录无法读取，将按云端清单核对: %v", err)
	}
	if legacy != nil {
		defer legacy.Close()
	}
	for _, pid := range retain {
		if ctx.Err() != nil {
			return
		}
		if err = rt.mirrorOne(ctx, api, pid, legacy, false); err != nil {
			if ctx.Err() != nil {
				return
			}
			rt.mirrorReport(pid, mirrorProgress{State: "error", Detail: mirrorProgressError(err)})
			log.Printf("项目云端保留同步未完成（项目 %s）：%s", pid, mirrorProgressError(err))
			if pmcloud.IsCode(err, "QUOTA_EXCEEDED") {
				return
			}
		}
	}
}

type mirrorProjectRun struct {
	moveMu     sync.Mutex
	rt         *Runtime
	db, legacy *sql.DB
	api        *pmcloud.Storage
	project    *store.Project
	share      *store.Share
	root       *os.Root
	absolute   string
	initial    os.FileInfo
}

func (rt *Runtime) mirrorOne(ctx context.Context, api *pmcloud.Storage, pid string, legacy *sql.DB, force bool) (runErr error) {
	defer func() {
		if runErr != nil {
			rt.mirrorHeadVerified(pid, time.Time{})
		}
	}()
	p, err := rt.st.ProjectByID(pid)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	sh, err := rt.st.ShareByID(p.ShareID)
	if err != nil {
		return err
	}
	abs := rt.st.ProjectPath(sh, p)
	root, err := os.OpenRoot(abs)
	if err != nil {
		return err
	}
	defer root.Close()
	initial, err := root.Stat(".")
	if err != nil {
		return err
	}
	db, err := rt.openMirrorIndex(pid)
	if err != nil {
		return err
	}
	defer db.Close()
	run := mirrorProjectRun{rt: rt, db: db, legacy: legacy, api: api, project: p, share: sh, root: root, absolute: abs, initial: initial}
	report := func(n int) { rt.mirrorReport(pid, mirrorProgress{State: "checking", Done: n}) }
	if err = mirrorObserve(ctx, db, root, abs, p.Categories, force, report); err != nil {
		return err
	}
	var pending bool
	if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pending)").Scan(&pending); err != nil {
		return err
	}
	anchor, err := mirrorMeta(ctx, db, "remote")
	if err != nil {
		return err
	}
	if force || pending || len(anchor) != 64 || rt.mirrorHeadDue(pid, time.Now()) {
		if err = mirrorRefreshRemote(ctx, db, api, pid); err != nil {
			return err
		}
		rt.mirrorHeadVerified(pid, time.Now())
	}
	return run.apply(ctx)
}

func (r *mirrorProjectRun) stillBound() error {
	st, err := os.Stat(r.absolute)
	if err != nil {
		return err
	}
	if !os.SameFile(st, r.initial) {
		return errors.New("项目库位置在核对期间已改变")
	}
	p, err := r.rt.st.ProjectByID(r.project.ID)
	if err != nil {
		return err
	}
	sh, err := r.rt.st.ShareByID(p.ShareID)
	if err != nil {
		return err
	}
	if r.rt.st.ProjectPath(sh, p) != r.absolute || !equalMirrorCats(p.Categories, r.project.Categories) {
		return errors.New("项目绑定或分类已变更")
	}
	return nil
}
func equalMirrorCats(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type mirrorEntry struct {
	k                                                string
	local, remote                                    bool
	size, mtime, remoteSize, id                      int64
	stamp, sha, op, opsha, remoteSHA, remoteCategory string
}

func (r *mirrorProjectRun) batch(ctx context.Context, after string, remove bool) ([]mirrorEntry, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT p.path,l.path IS NOT NULL,COALESCE(l.size,0),COALESCE(l.mtime,0),COALESCE(l.stamp,''),COALESCE(l.sha,''),COALESCE(l.op,''),COALESCE(l.opsha,''),r.path IS NOT NULL,COALESCE(r.id,0),COALESCE(r.size,0),COALESCE(r.sha,''),COALESCE(t.category,'') FROM pending p LEFT JOIN local l ON p.path=l.path LEFT JOIN remote r ON p.path=r.path LEFT JOIN remote_targets t ON t.path=r.path AND t.id=r.id WHERE p.path>? AND (l.path IS NULL AND r.path IS NOT NULL)=? ORDER BY p.path LIMIT 128`, after, remove)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]mirrorEntry, 0, 128)
	for rows.Next() {
		var e mirrorEntry
		if err := rows.Scan(&e.k, &e.local, &e.size, &e.mtime, &e.stamp, &e.sha, &e.op, &e.opsha, &e.remote, &e.id, &e.remoteSize, &e.remoteSHA, &e.remoteCategory); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// A replacement disk can present a readable but empty directory at the old
// path. Preserve its unmatched cloud files until this binding actually sees
// them; files it later observes and deletes still follow normal rules.
func (r *mirrorProjectRun) protectRebind(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	flag, err := mirrorMeta(ctx, tx, "protect_rebind")
	if err != nil {
		return err
	}
	if flag == "1" {
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO preserved SELECT path FROM remote WHERE NOT EXISTS(SELECT 1 FROM local WHERE local.path=remote.path)"); err != nil {
			return err
		}
		if err = setMirrorMeta(ctx, tx, "protect_rebind", ""); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM preserved WHERE EXISTS(SELECT 1 FROM local WHERE local.path=preserved.path) OR NOT EXISTS(SELECT 1 FROM remote WHERE remote.path=preserved.path)"); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *mirrorProjectRun) apply(ctx context.Context) error {
	if err := r.protectRebind(ctx); err != nil {
		return err
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT count(*) FROM pending").Scan(&total); err != nil {
		return err
	}
	done := 0
	report := func() { r.rt.mirrorReport(r.project.ID, mirrorProgress{State: "syncing", Done: done, Total: total}) }
	if total > 0 {
		report()
	}
	var first error
	unsettled := false
	for _, removing := range []bool{false, true} {
		if removing && (first != nil || unsettled) {
			break
		}
		after := ""
		for {
			if err := cloudio.Wait(ctx, 0); err != nil {
				return err
			}
			rows, err := r.batch(ctx, after, removing)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			if err = r.stillBound(); err != nil {
				return err
			}
			after = rows[len(rows)-1].k
			if removing {
				if err = r.drop(ctx, rows); err != nil {
					return err
				}
				done += len(rows)
				report()
				continue
			}
			waiting, problem := r.syncBatch(ctx, rows, func() {
				done++
				if done%16 == 0 {
					report()
				}
			})
			unsettled = unsettled || waiting
			if problem != nil {
				if ctx.Err() != nil || pmcloud.IsCode(problem, "QUOTA_EXCEEDED") {
					return problem
				}
				if first == nil {
					first = problem
				}
			}
			report()
		}
	}
	if first != nil {
		return first
	}
	if !unsettled {
		r.rt.mirrorReport(r.project.ID, mirrorProgress{State: "ready", Done: done, Total: done})
	}
	return nil
}

// Two workers overlap remote round-trips. Both share the service I/O budget;
// directory deletions only begin once every producer completed successfully.
func (r *mirrorProjectRun) syncBatch(ctx context.Context, items []mirrorEntry, onDone func()) (bool, error) {
	jobs := make(chan mirrorEntry, len(items))
	results := make(chan error, len(items))
	waiting := false
	for _, e := range items {
		if e.local && time.Since(time.Unix(0, e.mtime)) < cloudMirrorSettle {
			waiting = true
			continue
		}
		jobs <- e
	}
	close(jobs)
	n := len(jobs)
	var wg sync.WaitGroup
	for i := 0; i < min(2, n); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer scanBackground()()
			for e := range jobs {
				if err := ctx.Err(); err != nil {
					results <- err
					continue
				}
				var err error
				if e.local {
					err = r.syncFile(ctx, &e)
				}
				if err == nil {
					_, err = r.db.ExecContext(ctx, "DELETE FROM pending WHERE path=?", e.k)
				}
				results <- err
			}
		}()
	}
	var first error
	for i := 0; i < n; i++ {
		if err := <-results; err != nil {
			if first == nil || pmcloud.IsCode(err, "QUOTA_EXCEEDED") {
				first = err
			}
			continue
		}
		onDone()
	}
	wg.Wait()
	return waiting, first
}

func (r *mirrorProjectRun) drop(ctx context.Context, rows []mirrorEntry) error {
	if err := r.stillBound(); err != nil {
		return err
	}
	var allowed []mirrorEntry
	for _, e := range rows {
		var held bool
		if err := r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM preserved WHERE path=?)", e.k).Scan(&held); err != nil {
			return err
		}
		if !held {
			allowed = append(allowed, e)
		} else if _, err := r.db.ExecContext(ctx, "DELETE FROM pending WHERE path=?", e.k); err != nil {
			return err
		}
	}
	rows = allowed
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, e := range rows {
		cat, _, _ := strings.Cut(e.k, "/")
		enabled := false
		for _, c := range r.project.Categories {
			if c == cat {
				enabled = true
				break
			}
		}
		if enabled {
			catInfo, err := r.root.Lstat(cat)
			if err != nil {
				return err
			}
			if !catInfo.IsDir() {
				return fmt.Errorf("已登记分类目录暂不可读：%s", cat)
			}
		}
		st, err := r.root.Lstat(filepath.FromSlash(e.k))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && st.Mode().IsRegular() {
			visible, err := mirrorVisible(r.root, e.k)
			if err != nil {
				return err
			}
			if visible {
				exact, err := mirrorExactPath(ctx, r.root, e.k)
				if err != nil {
					return err
				}
				if exact {
					return fmt.Errorf("撤回前文件重新出现：%s", e.k)
				}
			}
		}
		ids = append(ids, e.id)
	}
	if err := r.api.MirrorDropPage(ctx, r.project.ID, ids); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range rows {
		if _, err = tx.ExecContext(ctx, "DELETE FROM remote WHERE path=? AND id=?", e.k, e.id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM remote_targets WHERE path=? AND id=?", e.k, e.id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM pending WHERE path=?", e.k); err != nil {
			return err
		}
	}
	if err = setMirrorMeta(ctx, tx, "remote", "changed"); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *mirrorProjectRun) verifyFile(f *os.File, e *mirrorEntry) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	named, err := r.root.Lstat(filepath.FromSlash(e.k))
	if err != nil {
		return err
	}
	stamp, _ := fastScanFileStamp(f, st)
	if !st.Mode().IsRegular() || !os.SameFile(st, named) || st.Size() != e.size || st.ModTime().UnixNano() != e.mtime || stamp.ID != e.stamp {
		return errors.New("源文件在核对期间已变化")
	}
	return nil
}

var mirrorHashBuffers = sync.Pool{New: func() any { return new([128 << 10]byte) }}

func mirrorDigest(ctx context.Context, f *os.File) (string, error) {
	h := sha256.New()
	buf := mirrorHashBuffers.Get().(*[128 << 10]byte)
	defer mirrorHashBuffers.Put(buf)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf[:])
		if n > 0 {
			if waitErr := cloudio.Wait(ctx, n); waitErr != nil {
				return "", waitErr
			}
			h.Write(buf[:n])
		}
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

func (r *mirrorProjectRun) targetIn(k, category string) pmcloud.Target {
	rest := k
	if category != "" {
		rest = strings.TrimPrefix(k, category+"/")
	}
	rel, name := path.Split(rest)
	return pmcloud.Target{ShareID: r.share.ID, ProjectID: r.project.ID, Category: category, RelDir: strings.TrimSuffix(rel, "/"), Name: name}
}
func (r *mirrorProjectRun) target(k string) pmcloud.Target {
	top, _, nested := strings.Cut(k, "/")
	if nested {
		for _, cat := range r.project.Categories {
			if top == cat {
				return r.targetIn(k, cat)
			}
		}
	}
	return r.targetIn(k, "")
}

// Move only a cloud record whose old path has been proven missing. A copy
// with identical contents must keep both names.
// Windows accepts either casing. Use the directory entries when an old
// spelling still opens even though the index saw it disappear.
func mirrorExactPath(ctx context.Context, root *os.Root, k string) (bool, error) {
	if runtime.GOOS != "windows" {
		return true, nil
	}
	parent := "."
	for _, part := range strings.Split(k, "/") {
		dir, err := root.Open(filepath.FromSlash(parent))
		if err != nil {
			return false, err
		}
		found := false
		for !found {
			if err = cloudio.Wait(ctx, 0); err != nil {
				dir.Close()
				return false, err
			}
			entries, e := dir.ReadDir(128)
			for _, d := range entries {
				if d.Name() == part {
					found = true
					break
				}
			}
			if e != nil {
				if e != io.EOF {
					dir.Close()
					return false, e
				}
				break
			}
		}
		dir.Close()
		if !found {
			return false, nil
		}
		parent = path.Join(parent, part)
	}
	return true, nil
}

func (r *mirrorProjectRun) tryMove(ctx context.Context, e *mirrorEntry, dst pmcloud.Target) (bool, error) {
	r.moveMu.Lock()
	defer r.moveMu.Unlock()
	var oldPath, oldCategory string
	var id int64
	err := r.db.QueryRowContext(ctx, `SELECT r.path,r.id,t.category FROM remote r JOIN remote_targets t ON t.path=r.path AND t.id=r.id WHERE r.sha=? AND r.size=? AND r.path<>?
 AND NOT EXISTS(SELECT 1 FROM local l WHERE l.path=r.path) AND NOT EXISTS(SELECT 1 FROM preserved p WHERE p.path=r.path) ORDER BY r.id LIMIT 1`, e.sha, e.size, e.k).Scan(&oldPath, &id, &oldCategory)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = r.stillBound(); err != nil {
		return false, err
	}
	if _, err = r.root.Lstat(filepath.FromSlash(oldPath)); err == nil {
		exact, e := mirrorExactPath(ctx, r.root, oldPath)
		if e != nil || exact {
			return false, e
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	src := r.targetIn(oldPath, oldCategory)
	old := pmcloud.MirrorFile{FileID: id, Category: src.Category, RelDir: src.RelDir, Name: src.Name, Size: e.size, SHA256: e.sha}
	err = r.moveRecord(ctx, oldPath, e.k, old, dst)
	if pmcloud.IsCode(err, "MIRROR_CONFLICT") || pmcloud.IsCode(err, "MIRROR_CHANGED") || pmcloud.IsCode(err, "NOT_FOUND") || pmcloud.IsCode(err, "NOT_SUPPORTED") {
		return false, nil
	}
	return err == nil, err
}

func (r *mirrorProjectRun) moveRecord(ctx context.Context, oldPath, newPath string, old pmcloud.MirrorFile, dst pmcloud.Target) error {
	got, err := r.api.MirrorMove(ctx, r.project.ID, old, dst)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM remote WHERE path=? AND id=?", oldPath, old.FileID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO remote(path,id,size,sha) VALUES(?,?,?,?) ON CONFLICT(path) DO UPDATE SET id=excluded.id,size=excluded.size,sha=excluded.sha", newPath, got.FileID, got.Size, got.SHA256); err != nil {
		return err
	}
	if err = mirrorSaveTarget(ctx, tx, newPath, got.FileID, got.Category); err != nil {
		return err
	}
	if newPath != oldPath {
		if _, err = tx.ExecContext(ctx, "DELETE FROM remote_targets WHERE path=? AND id=?", oldPath, old.FileID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM pending WHERE path=?", oldPath); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE local SET op='',opsha='' WHERE path=?", newPath); err != nil {
		return err
	}
	if err = setMirrorMeta(ctx, tx, "remote", "changed"); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return nil
}

func (r *mirrorProjectRun) syncFile(ctx context.Context, e *mirrorEntry) error {
	f, err := r.root.Open(filepath.FromSlash(e.k))
	if err != nil {
		return err
	}
	defer f.Close()
	if err = r.verifyFile(f, e); err != nil {
		return err
	}
	var small []byte
	if e.sha == "" {
		if e.size <= 256<<10 {
			if err = cloudio.Wait(ctx, int(e.size)); err != nil {
				return err
			}
			small = make([]byte, int(e.size))
			if _, err = io.ReadFull(f, small); err != nil {
				return err
			}
			sum := sha256.Sum256(small)
			e.sha = hex.EncodeToString(sum[:])
		} else {
			e.sha, err = mirrorDigest(ctx, f)
			if err != nil {
				return err
			}
		}
		if err = r.verifyFile(f, e); err != nil {
			return err
		}
		if _, err = r.db.ExecContext(ctx, "UPDATE local SET sha=? WHERE path=?", e.sha, e.k); err != nil {
			return err
		}
	}
	target := r.target(e.k)
	if e.remote && e.remoteCategory != target.Category {
		old := r.targetIn(e.k, e.remoteCategory)
		record := pmcloud.MirrorFile{FileID: e.id, Category: old.Category, RelDir: old.RelDir, Name: old.Name, Size: e.remoteSize, SHA256: e.remoteSHA}
		if err = r.moveRecord(ctx, e.k, e.k, record, target); err != nil {
			return err
		}
		e.op, e.opsha = "", ""
	}
	if e.remote && e.size == e.remoteSize && e.sha == e.remoteSHA {
		return nil
	}
	if e.op == "" || e.opsha != e.sha {
		e.op = ""
		if r.legacy != nil {
			err = r.legacy.QueryRowContext(ctx, "SELECT op FROM operations WHERE path=? AND sha=?", filepath.Join(r.absolute, filepath.FromSlash(e.k)), e.sha).Scan(&e.op)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if e.op == "" {
			e.op = pmcloud.NewOpID()
		}
	}
	if !e.remote {
		moved, err := r.tryMove(ctx, e, target)
		if err != nil || moved {
			return err
		}
	}
	req := pmcloud.UploadReq{Target: target, Size: e.size, SHA256: e.sha}
	for attempt := 0; attempt < 3; attempt++ {
		req.OpID = e.op
		if _, err = r.db.ExecContext(ctx, "UPDATE local SET op=?,opsha=? WHERE path=?", e.op, e.sha, e.k); err != nil {
			return err
		}
		if r.legacy != nil {
			// sqlite journal above now owns this operation. An old ready op must
			// never be reused for a later deletion/recreation of this path.
			if _, err = r.legacy.ExecContext(ctx, "DELETE FROM operations WHERE op=? AND path=?", e.op, filepath.Join(r.absolute, filepath.FromSlash(e.k))); err != nil {
				return err
			}
		}
		plan, err := r.api.MirrorInit(ctx, req)
		if pmcloud.IsCode(err, "UPLOAD_EXPIRED") {
			e.op = pmcloud.NewOpID()
			continue
		}
		if err != nil {
			return err
		}
		if plan.FileID <= 0 || (plan.Done && plan.State != "ready") {
			return errors.New("未获取云端对象确认")
		}
		if !plan.Done {
			if small != nil {
				err = pmcloud.PutScanBuffer(ctx, small, e.sha, *plan)
			} else {
				err = pmcloud.PutMirrorParts(ctx, f, e.size, e.sha, *plan)
			}
			if errors.Is(err, pmcloud.ErrURLExpired) {
				continue
			} else if err != nil {
				return err
			}
			if err = r.verifyFile(f, e); err != nil {
				return err
			}
			if err = r.api.MirrorComplete(ctx, plan.FileID); pmcloud.IsCode(err, "UPLOAD_EXPIRED") {
				e.op = pmcloud.NewOpID()
				continue
			} else if err != nil {
				return err
			}
		}
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, "INSERT INTO remote(path,id,size,sha) VALUES(?,?,?,?) ON CONFLICT(path) DO UPDATE SET id=excluded.id,size=excluded.size,sha=excluded.sha", e.k, plan.FileID, e.size, e.sha); err != nil {
			return err
		}
		if err = mirrorSaveTarget(ctx, tx, e.k, plan.FileID, target.Category); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE local SET op='',opsha='' WHERE path=?", e.k); err != nil {
			return err
		}
		if err = setMirrorMeta(ctx, tx, "remote", "changed"); err != nil {
			return err
		}
		return tx.Commit()
	}
	return errors.New("云端上传地址已过期，等待续传")
}
