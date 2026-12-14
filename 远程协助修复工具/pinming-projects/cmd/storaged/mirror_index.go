package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"pinming-projects/internal/cloudio"
)

// Each project has its own disposable cache. The library and the COS objects
// are authoritative. Keeping the remote view in SQLite also bounds paging RAM.
const mirrorSchema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY,value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS local (
 path TEXT PRIMARY KEY, size INTEGER NOT NULL, mtime INTEGER NOT NULL, stamp TEXT NOT NULL,
 sha TEXT NOT NULL DEFAULT '', op TEXT NOT NULL DEFAULT '', opsha TEXT NOT NULL DEFAULT '', observed INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS local_sweep ON local(observed);
CREATE INDEX IF NOT EXISTS local_case ON local(path COLLATE NOCASE);
CREATE TABLE IF NOT EXISTS dirs (path TEXT PRIMARY KEY, fileid TEXT NOT NULL, observed INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS dirs_fileid ON dirs(fileid);
CREATE TABLE IF NOT EXISTS remote (path TEXT PRIMARY KEY,id INTEGER NOT NULL,size INTEGER NOT NULL,sha TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS remote_targets (path TEXT PRIMARY KEY,id INTEGER NOT NULL,category TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS pending (path TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS preserved(path TEXT PRIMARY KEY);
CREATE INDEX IF NOT EXISTS remote_id ON remote(id);
CREATE INDEX IF NOT EXISTS remote_digest ON remote(sha,size);
CREATE TRIGGER IF NOT EXISTS mirror_li AFTER INSERT ON local BEGIN INSERT INTO pending SELECT new.path WHERE NOT EXISTS (SELECT 1 FROM pending WHERE path=new.path); END;
CREATE TRIGGER IF NOT EXISTS mirror_lu AFTER UPDATE OF observed ON local WHEN new.sha='' OR new.size<>old.size OR new.mtime<>old.mtime OR new.stamp<>old.stamp BEGIN INSERT INTO pending SELECT new.path WHERE NOT EXISTS (SELECT 1 FROM pending WHERE path=new.path); END;
CREATE TRIGGER IF NOT EXISTS mirror_ld AFTER DELETE ON local BEGIN INSERT INTO pending SELECT old.path WHERE NOT EXISTS (SELECT 1 FROM pending WHERE path=old.path); END;
CREATE TRIGGER IF NOT EXISTS mirror_ri AFTER INSERT ON remote BEGIN INSERT INTO pending SELECT new.path WHERE NOT EXISTS (SELECT 1 FROM pending WHERE path=new.path); END;
CREATE TRIGGER IF NOT EXISTS mirror_ru AFTER UPDATE ON remote BEGIN INSERT INTO pending SELECT new.path WHERE NOT EXISTS (SELECT 1 FROM pending WHERE path=new.path); END;
CREATE TRIGGER IF NOT EXISTS mirror_rd AFTER DELETE ON remote BEGIN INSERT INTO pending SELECT old.path WHERE NOT EXISTS (SELECT 1 FROM pending WHERE path=old.path); END;
`

func mirrorDB(name string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", name)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA cache_size=-2048; PRAGMA temp_store=FILE;"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (rt *Runtime) openMirrorIndex(pid string) (*sql.DB, error) {
	db, err := mirrorDB(mirrorIndexPath(rt.st.Root(), pid))
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(mirrorSchema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Keep the old four-column remote table usable by previously installed builds.
// Scope and object ID are committed together with the corresponding cloud row.
func mirrorSaveTarget(ctx context.Context, tx *sql.Tx, path string, id int64, cat string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO remote_targets VALUES(?,?,?) ON CONFLICT(path) DO UPDATE SET id=excluded.id,category=excluded.category", path, id, cat)
	return err
}

type mirrorQueries interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func mirrorMeta(ctx context.Context, q mirrorQueries, key string) (string, error) {
	var s string
	err := q.QueryRowContext(ctx, "SELECT value FROM meta WHERE key=?", key).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return s, err
}
func setMirrorMeta(ctx context.Context, q mirrorQueries, key, s string) error {
	_, err := q.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, s)
	return err
}

type mirrorCacheItem struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
	SHA   string `json:"sha"`
	OpID  string `json:"op"`
	OpSHA string `json:"opSha"`
}

// Older clients persisted their whole hash map in one JSON document. Import it
// once as a stream, without deleting it (an older client may be reinstalled).
// A legacy row has no file change stamp: confirm the digest from the source
// before using its in-flight COS operation ID.
func (rt *Runtime) openMirrorLegacy(ctx context.Context) (*sql.DB, error) {
	src := rt.cloudDir("mirror-cache.json")
	info, err := os.Stat(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	db, err := mirrorDB(rt.cloudDir("mirror-v2", "legacy.sqlite"))
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	if _, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY,value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS operations(path TEXT PRIMARY KEY,sha TEXT NOT NULL,op TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
	prev, err := mirrorMeta(ctx, db, "source")
	if err != nil {
		return nil, err
	}
	if key != prev {
		f, e := os.Open(src)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		if _, e = tx.ExecContext(ctx, "DELETE FROM operations"); e != nil {
			return nil, e
		}
		dec := json.NewDecoder(f)
		t, e := dec.Token()
		if e != nil || t != json.Delim('{') {
			return nil, errors.New("旧版镜像索引格式异常")
		}
		for i := 0; dec.More(); i++ {
			if i%128 == 0 {
				if e = cloudio.Wait(ctx, 0); e != nil {
					return nil, e
				}
			}
			name, e := dec.Token()
			if e != nil {
				return nil, e
			}
			path, valid := name.(string)
			if !valid {
				return nil, errors.New("旧版镜像索引路径无效")
			}
			var row mirrorCacheItem
			if e = dec.Decode(&row); e != nil {
				return nil, e
			}
			if row.OpID != "" && row.OpSHA != "" {
				if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO operations VALUES(?,?,?)", path, row.OpSHA, row.OpID); e != nil {
					return nil, e
				}
			}
		}
		if t, e = dec.Token(); e != nil || t != json.Delim('}') {
			return nil, errors.New("旧版镜像索引不完整")
		}
		if _, e = dec.Token(); e != io.EOF {
			return nil, errors.New("旧版镜像索引含额外内容")
		}
		if e = setMirrorMeta(ctx, tx, "source", key); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
	}
	ok = true
	return db, nil
}
