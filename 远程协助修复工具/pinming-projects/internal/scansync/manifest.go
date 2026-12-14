package scansync

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const manifestSchema = `
CREATE TABLE IF NOT EXISTS sync_target (
  id INTEGER PRIMARY KEY CHECK(id = 1),
  root TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sync_source (
  id INTEGER PRIMARY KEY CHECK(id = 1),
  binding TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sync_files (
  path_key TEXT PRIMARY KEY,
  path TEXT NOT NULL,
  remote_size INTEGER NOT NULL,
  remote_mtime TEXT NOT NULL,
  local_hash TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sync_pending (
  id INTEGER PRIMARY KEY CHECK(id = 1),
  path TEXT NOT NULL,
  remote_size INTEGER NOT NULL,
  remote_mtime TEXT NOT NULL,
  local_hash TEXT NOT NULL,
  temp TEXT NOT NULL,
  replacing INTEGER NOT NULL
);
`

type fileRecord struct {
	path       string
	size       int64
	modifiedAt string
	hash       string
}

type pendingFile struct {
	fileRecord
	temp      string
	replacing bool
}

func openManifest(filename, root string) (*sql.DB, error) {
	if !filepath.IsAbs(filename) || strings.ContainsRune(filename, '?') {
		return nil, fmt.Errorf("同步记录位置无效")
	}
	rel, err := filepath.Rel(root, filename)
	if err == nil && filepath.IsLocal(rel) {
		return nil, fmt.Errorf("同步记录需保存在同步文件夹外")
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filename+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := initializeManifest(db, root); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func initializeManifest(db *sql.DB, root string) error {
	if _, err := db.Exec(manifestSchema); err != nil {
		return err
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO sync_target(id, root) VALUES (1, ?)", root); err != nil {
		return err
	}
	var recorded string
	if err := db.QueryRow("SELECT root FROM sync_target WHERE id = 1").Scan(&recorded); err != nil {
		return err
	}
	if !sameLocalPath(root, recorded) {
		return fmt.Errorf("同步记录与此本机位置不匹配")
	}
	return nil
}

// The first strict view identifies the share's storage directory. Legacy
// views can still download but cannot replace or clear this identity.
func bindSource(db *sql.DB, binding string) error {
	if binding == "" {
		return nil
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO sync_source(id, binding) VALUES (1, ?)", binding); err != nil {
		return fmt.Errorf("保存储存端扫描目录标识：%w", err)
	}
	var recorded string
	if err := db.QueryRow("SELECT binding FROM sync_source WHERE id = 1").Scan(&recorded); err != nil {
		return fmt.Errorf("读取储存端扫描目录标识：%w", err)
	}
	if binding != recorded {
		return fmt.Errorf("储存端已更换此共享的扫描目录。已保留本机副本，请选择新的本机位置后继续同步")
	}
	return nil
}

func loadFiles(db *sql.DB) (map[string]fileRecord, error) {
	rows, err := db.Query("SELECT path_key, path, remote_size, remote_mtime, local_hash FROM sync_files")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := make(map[string]fileRecord)
	for rows.Next() {
		var key string
		var file fileRecord
		if err := rows.Scan(&key, &file.path, &file.size, &file.modifiedAt, &file.hash); err != nil {
			return nil, err
		}
		if !validFileRecord(file) || key != pathKey(file.path) {
			return nil, fmt.Errorf("本机同步记录已损坏")
		}
		files[key] = file
	}
	return files, rows.Err()
}

func loadPending(db *sql.DB) (pendingFile, error) {
	var file pendingFile
	err := db.QueryRow("SELECT path, remote_size, remote_mtime, local_hash, temp, replacing FROM sync_pending WHERE id = 1").
		Scan(&file.path, &file.size, &file.modifiedAt, &file.hash, &file.temp, &file.replacing)
	if err == sql.ErrNoRows {
		return pendingFile{}, nil
	}
	return file, err
}

func beginPending(db *sql.DB, file pendingFile) error {
	_, err := db.Exec("INSERT INTO sync_pending VALUES (1, ?, ?, ?, '', ?, ?)",
		file.path, file.size, file.modifiedAt, file.temp, file.replacing)
	return err
}

func savePendingHash(db *sql.DB, hash string) error {
	_, err := db.Exec("UPDATE sync_pending SET local_hash = ? WHERE id = 1", hash)
	return err
}

func discardPending(db *sql.DB) error {
	_, err := db.Exec("DELETE FROM sync_pending WHERE id = 1")
	return err
}

func commitPending(db *sql.DB, file fileRecord) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO sync_files VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(path_key) DO UPDATE SET path=excluded.path, remote_size=excluded.remote_size,
		remote_mtime=excluded.remote_mtime, local_hash=excluded.local_hash`,
		pathKey(file.path), file.path, file.size, file.modifiedAt, file.hash)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM sync_pending WHERE id = 1"); err != nil {
		return err
	}
	return tx.Commit()
}

func untrackFile(db *sql.DB, key string) error {
	_, err := db.Exec("DELETE FROM sync_files WHERE path_key = ?", key)
	return err
}
