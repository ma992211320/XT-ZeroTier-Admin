package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pinming-projects/internal/cloudio"
	"pinming-projects/internal/store"
)

// Kept independently of the upload/cache protocol: a missing detail index can
// delay reporting, but must not restart a transfer or block a website commit.
func scanDetailsPath(root, id string) string {
	return strings.TrimSuffix(scanCloudFilePath(root, id, "details"), ".json") + ".sqlite"
}

func openScanDetailsWriter(name string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return nil, err
	}
	uri, err := store.SQLiteFileURI(name)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", uri+"?mode=rwc&_pragma=busy_timeout(2000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-2048)")
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

const scanDetailsSchema = `
CREATE TABLE IF NOT EXISTS scan_view (
 id INTEGER PRIMARY KEY CHECK(id=1), base TEXT NOT NULL, known INTEGER NOT NULL,
 candidate TEXT NOT NULL, observed TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS scan_files (
 path TEXT PRIMARY KEY, size INTEGER NOT NULL, matched INTEGER NOT NULL) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS scan_files_matched ON scan_files(matched,path);
`

type scanDetailVersion struct {
	base, candidate, observed string
	known                     bool
}

func readScanDetailVersion(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (scanDetailVersion, error) {
	var v scanDetailVersion
	err := q.QueryRowContext(ctx, "SELECT base,known,candidate,observed FROM scan_view WHERE id=1").Scan(&v.base, &v.known, &v.candidate, &v.observed)
	return v, err
}

// Atomically replaces the last complete observation. Half a listing must never
// mask files or mark them synced when the source changes or the service stops.
func replaceScanDetails(ctx context.Context, name string, v scanDetailVersion, walk func(func(scanCloudFile) error) error) error {
	db, err := openScanDetailsWriter(name)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, scanDetailsSchema+"DELETE FROM scan_files"); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO scan_files(path,size,matched) VALUES(?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	count := 0
	err = walk(func(f scanCloudFile) error {
		if f.Dir {
			return nil
		}
		if count%128 == 0 {
			if err := cloudio.Wait(ctx, 0); err != nil {
				return err
			}
		}
		count++
		_, err := stmt.ExecContext(ctx, f.Path, f.Size, f.FileID > 0)
		return err
	})
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO scan_view(id,base,known,candidate,observed) VALUES(1,?,?,?,?)", v.base, v.known, v.candidate, v.observed); err != nil {
		return err
	}
	return tx.Commit()
}

func scanDetailVersionAt(ctx context.Context, name string) (scanDetailVersion, error) {
	db, err := openDetailsDB(name)
	if err != nil {
		return scanDetailVersion{}, err
	}
	defer db.Close()
	return readScanDetailVersion(ctx, db)
}

// The user may open the window immediately after upgrading. Import .57's local
// manifest in the background, including an acknowledged commit with a lost HTTP
// response; a pending manifest alone is not evidence. Never read the share here.
func restoreScanDetails(ctx context.Context, root, id, active string) {
	if active == "" {
		return
	}
	name := scanDetailsPath(root, id)
	prior, priorErr := scanDetailVersionAt(ctx, name)
	if priorErr == nil && (prior.candidate == active || (prior.known && prior.base == active)) {
		return
	}
	priorObservation, _ := time.Parse(time.RFC3339Nano, prior.observed)
	defer scanBackground()()
	for _, kind := range []string{"pending", "manifest"} {
		file := scanCloudFilePath(root, id, kind)
		info, err := os.Stat(file)
		if err != nil || info.ModTime().Before(priorObservation) {
			continue
		}
		v := scanDetailVersion{base: active, known: true, candidate: active, observed: info.ModTime().UTC().Format(time.RFC3339Nano)}
		err = replaceScanDetails(ctx, name, v, func(visit func(scanCloudFile) error) error {
			_, err := visitScanManifest(ctx, file, active, nil, func(f scanCloudFile) error {
				if !f.Dir && f.FileID < 1 {
					return errors.New("已发布清单缺少文件确认记录")
				}
				return visit(f)
			})
			return err
		})
		if err == nil || ctx.Err() != nil {
			return
		}
	}
}

// Called before staging/reusing a new batch; at this point FileID is evidence
// from the previous ACTIVE manifest only. Staging mutates the same files slice.
func observeScanDetails(ctx context.Context, root, id, active string, known, identical bool, files []scanCloudFile) bool {
	name := scanDetailsPath(root, id)
	v := scanDetailVersion{base: active, known: known, observed: time.Now().UTC().Format(time.RFC3339Nano)}
	if identical && active != "" {
		if old, err := scanDetailVersionAt(ctx, name); err == nil && old.candidate == active {
			return true
		}
		v.candidate = active
	}
	err := replaceScanDetails(ctx, name, v, func(visit func(scanCloudFile) error) error {
		for _, f := range files {
			if err := visit(f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		log.Printf("无法更新扫描共享文件明细（%s）：%v", id, err)
	}
	return err == nil
}

// Only complete, verified staged listings can acquire a candidate. The page
// reader checks it against the authenticated active snapshot on every request.
func stageScanDetails(ctx context.Context, root, id, candidate string) {
	db, err := openScanDetailsWriter(scanDetailsPath(root, id))
	if err == nil {
		defer db.Close()
		_, err = db.ExecContext(ctx, "UPDATE scan_view SET candidate=? WHERE id=1", candidate)
	}
	if err != nil && ctx.Err() == nil {
		log.Printf("无法保存扫描共享的待发布明细（%s）：%v", id, err)
	}
}

// Forget snapshots when a local admin disables the share: it can then be
// rebound to a different directory under the same share ID. Never unlink a live
// SQLite database or its WAL while the service or another settings window reads it.
func forgetScanDetails(ctx context.Context, root, id string) error {
	name := scanDetailsPath(root, id)
	if _, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	db, err := openScanDetailsWriter(name)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, scanDetailsSchema+"DELETE FROM scan_view; DELETE FROM scan_files;"); err != nil {
		return err
	}
	return tx.Commit()
}

// Read both the version and file rows from one committed inventory. The writer
// may be replacing the whole share while a settings window is open.
func withScanDetailSnapshot(ctx context.Context, root, id string, read func(*sql.Tx, scanDetailVersion) error) (string, error) {
	db, err := openDetailsDB(scanDetailsPath(root, id))
	if errors.Is(err, os.ErrNotExist) {
		return "等待储存服务建立文件明细。首次完整扫描前还没有可列出的文件。", nil
	}
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	v, err := readScanDetailVersion(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) || (err != nil && strings.Contains(err.Error(), "no such table: scan_view")) {
		return "储存服务正在建立文件明细，完成后可刷新。", nil
	}
	if err != nil {
		return "", err
	}
	note := "按最近一次完整文件清单显示。新增、修改和删除会在下次完整检查后体现。"
	if t, err := time.Parse(time.RFC3339Nano, v.observed); err == nil {
		note += " 清单记录时间 " + t.Local().Format("2006-01-02 15:04:05") + "。"
	}
	return note, read(tx, v)
}

type scanFileState struct {
	status, reason string
}

func (v scanDetailVersion) fileStates(active string) (matched, different scanFileState) {
	switch {
	case active != "" && active == v.candidate:
		matched = scanFileState{"synced", "此版本已由网站确认发布"}
		return matched, matched
	case active == "":
		matched = scanFileState{"unsynced", "网站尚无已发布版本"}
		return matched, matched
	case active == v.base && v.known:
		return scanFileState{"synced", "上次检查的本地文件与已发布版本一致"}, scanFileState{"unsynced", "新增或变更的文件尚未发布"}
	default:
		matched = scanFileState{"checking", "等待核对网站活动版本"}
		return matched, matched
	}
}

func scanSyncCounts(ctx context.Context, root, id, active string) (SyncDetailCounts, error) {
	var counts SyncDetailCounts
	note, err := withScanDetailSnapshot(ctx, root, id, func(tx *sql.Tx, v scanDetailVersion) error {
		// COUNT(*) uses the SQLite b-tree count. Only mixed-state observations
		// need a second query, a covering-index count of unmatched files.
		var total int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM scan_files").Scan(&total); err != nil {
			return err
		}
		matched, different := v.fileStates(active)
		switch {
		case matched.status != different.status:
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM scan_files WHERE matched=0").Scan(&counts.Unsynced); err != nil {
				return err
			}
			counts.Synced = total - counts.Unsynced
		case matched.status == "synced":
			counts.Synced = total
		case matched.status == "unsynced":
			counts.Unsynced = total
		default:
			counts.Checking = total
		}
		counts.Complete = matched.status != "checking"
		return nil
	})
	counts.Note = note
	return counts, err
}

func scanSyncDetails(ctx context.Context, root, id, active string, q SyncDetailQuery) (SyncDetailPage, error) {
	page := SyncDetailPage{Rows: []SyncDetailRow{}}
	note, err := withScanDetailSnapshot(ctx, root, id, func(tx *sql.Tx, v scanDetailVersion) error {
		matched, different := v.fileStates(active)
		return readScanDetailPage(ctx, tx, matched, different, q, &page)
	})
	page.Note = note
	return page, err
}

func readScanDetailPage(ctx context.Context, tx *sql.Tx, matchedState, differentState scanFileState, q SyncDetailQuery, page *SyncDetailPage) error {
	filter := q.Filter
	if filter == "" {
		filter = "all"
	}
	where := "path>?"
	args := []any{q.After}
	if filter != "all" {
		a, b := matchedState.status == filter, differentState.status == filter
		if !a && !b {
			return nil
		}
		if a != b {
			where += " AND matched=?"
			args = append(args, a)
		}
	}
	if q.Search != "" {
		where += " AND instr(lower(path),lower(?))>0"
		args = append(args, q.Search)
	}
	limit := q.Limit
	if limit < 1 {
		limit = 100
	}
	limit = min(limit, 200)
	args = append(args, limit+1)
	rows, err := tx.QueryContext(ctx, "SELECT path,size,matched FROM scan_files WHERE "+where+" ORDER BY path LIMIT ?", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r SyncDetailRow
		var matched bool
		if err = rows.Scan(&r.Path, &r.Size, &matched); err != nil {
			return err
		}
		if len(page.Rows) == limit {
			page.Next = page.Rows[limit-1].Path
			break
		}
		r.Status, r.Reason = differentState.status, differentState.reason
		if matched {
			r.Status, r.Reason = matchedState.status, matchedState.reason
		}
		page.Rows = append(page.Rows, r)
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("读取扫描共享文件明细：%w", err)
	}
	return nil
}
