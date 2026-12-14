package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

func upsertTask(ex sqlExec, projectID string, t *ProjectTasks) error {
	if t.Steps == nil {
		t.Steps = []Step{}
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = ex.Exec(`INSERT INTO tasks(project_id, rev, updated_at, updated_by, body) VALUES(?,?,?,?,?)
		ON CONFLICT(project_id) DO UPDATE SET rev=excluded.rev, updated_at=excluded.updated_at, updated_by=excluded.updated_by, body=excluded.body`,
		projectID, t.Rev, t.UpdatedAt, t.UpdatedBy, string(b))
	return err
}

func (s *Store) loadTask(projectID string) (*ProjectTasks, error) {
	var body string
	err := s.db.QueryRow(`SELECT body FROM tasks WHERE project_id=?`, projectID).Scan(&body)
	if err != nil {
		return nil, err
	}
	var t ProjectTasks
	if err := json.Unmarshal([]byte(body), &t); err != nil {
		return nil, fmt.Errorf("任务数据损坏: %w", err)
	}
	if t.Steps == nil {
		t.Steps = []Step{}
	}
	return &t, nil
}

func (s *Store) deleteTask(projectID string) error {
	_, err := s.db.Exec(`DELETE FROM tasks WHERE project_id=?`, projectID)
	return err
}

func insertDriveLock(ex sqlExec, l DriveLock) error {
	_, err := ex.Exec(`INSERT INTO drive_locks(account_id, path, device_id, machine, name, last_beat) VALUES(?,?,?,?,?,?)
		ON CONFLICT(account_id, path) DO UPDATE SET device_id=excluded.device_id, machine=excluded.machine, name=excluded.name, last_beat=excluded.last_beat`,
		l.AccountID, l.Path, l.DeviceID, l.Machine, l.Name, l.LastBeat)
	return err
}

func (s *Store) readDriveLocks() []DriveLock {
	if s.db == nil {
		return nil
	}
	rows, err := s.db.Query(`SELECT account_id, path, device_id, machine, name, last_beat FROM drive_locks`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []DriveLock
	for rows.Next() {
		var l DriveLock
		if err := rows.Scan(&l.AccountID, &l.Path, &l.DeviceID, &l.Machine, &l.Name, &l.LastBeat); err != nil {
			return out
		}
		out = append(out, l)
	}
	return out
}

func (s *Store) writeDriveLocks(locks []DriveLock) error {
	if locks == nil {
		locks = []DriveLock{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.Exec(`DELETE FROM drive_locks`); err != nil {
		return err
	}
	for _, l := range locks {
		if err := insertDriveLock(tx, l); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

func upsertUpload(ex sqlExec, m uploadMeta) error {
	_, err := ex.Exec(`INSERT INTO upload_sessions(
		id, share_id, project_id, category, name, size, chunks, device_id, created_at,
		kind, scan_path, rel_dir, account_id, drive_rel
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		share_id=excluded.share_id, project_id=excluded.project_id, category=excluded.category,
		name=excluded.name, size=excluded.size, chunks=excluded.chunks, device_id=excluded.device_id,
		created_at=excluded.created_at, kind=excluded.kind, scan_path=excluded.scan_path,
		rel_dir=excluded.rel_dir, account_id=excluded.account_id, drive_rel=excluded.drive_rel`,
		m.ID, m.ShareID, m.ProjectID, m.Category, m.Name, m.Size, m.Chunks, m.DeviceID, m.CreatedAt,
		m.Kind, m.ScanPath, m.RelDir, m.AccountID, m.DriveRel)
	return err
}

func (s *Store) writeUploadMeta(m uploadMeta) error {
	return upsertUpload(s.db, m)
}

func (s *Store) readUploadMeta(id string) (*uploadMeta, error) {
	if _, err := SanitizeName(id); err != nil {
		return nil, ErrUploadNotFound
	}
	m := &uploadMeta{}
	err := s.db.QueryRow(`SELECT id, share_id, project_id, category, name, size, chunks, device_id, created_at,
		kind, scan_path, rel_dir, account_id, drive_rel FROM upload_sessions WHERE id=?`, id).Scan(
		&m.ID, &m.ShareID, &m.ProjectID, &m.Category, &m.Name, &m.Size, &m.Chunks, &m.DeviceID, &m.CreatedAt,
		&m.Kind, &m.ScanPath, &m.RelDir, &m.AccountID, &m.DriveRel)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		return nil, ErrUploadNotFound
	}
	return m, nil
}

func (s *Store) deleteUploadMeta(id string) {
	if s.db == nil {
		return
	}
	_, _ = s.db.Exec(`DELETE FROM upload_sessions WHERE id=?`, id)
}

func (s *Store) discardUpload(id string) {
	_ = os.RemoveAll(s.uploadDir(id))
	s.deleteUploadMeta(id)
}

func insertRecycle(ex sqlExec, m recycleMeta, taskBody string) error {
	_, err := ex.Exec(`INSERT INTO recycle_items(
		id, name, where_path, is_dir, size, deleted_at, deleted_by, deleted_dev, type, task_body
	) VALUES(?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		name=excluded.name, where_path=excluded.where_path, is_dir=excluded.is_dir, size=excluded.size,
		deleted_at=excluded.deleted_at, deleted_by=excluded.deleted_by, deleted_dev=excluded.deleted_dev,
		type=excluded.type, task_body=excluded.task_body`,
		m.ID, m.Name, m.Where, b2i(m.IsDir), m.Size, m.DeletedAt, m.DeletedBy, m.DeletedDev, m.Type, taskBody)
	return err
}

func (s *Store) insertRecycleMeta(m recycleMeta) error {
	return insertRecycle(s.db, m, "")
}

func (s *Store) readRecycleMeta(id string) (*recycleMeta, error) {
	if _, err := SanitizeName(id); err != nil {
		return nil, ErrBadFileID
	}
	m := &recycleMeta{}
	var isDir int
	err := s.db.QueryRow(`SELECT id, name, where_path, is_dir, size, deleted_at, deleted_by, deleted_dev, type FROM recycle_items WHERE id=?`, id).Scan(
		&m.ID, &m.Name, &m.Where, &isDir, &m.Size, &m.DeletedAt, &m.DeletedBy, &m.DeletedDev, &m.Type)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	m.IsDir = isDir != 0
	return m, nil
}

func (s *Store) listRecycleMeta() ([]recycleMeta, error) {
	rows, err := s.db.Query(`SELECT id, name, where_path, is_dir, size, deleted_at, deleted_by, deleted_dev, type FROM recycle_items ORDER BY deleted_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recycleMeta
	for rows.Next() {
		var m recycleMeta
		var isDir int
		if err := rows.Scan(&m.ID, &m.Name, &m.Where, &isDir, &m.Size, &m.DeletedAt, &m.DeletedBy, &m.DeletedDev, &m.Type); err != nil {
			return nil, err
		}
		m.IsDir = isDir != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) deleteRecycleMeta(id string) error {
	_, err := s.db.Exec(`DELETE FROM recycle_items WHERE id=?`, id)
	return err
}

func (s *Store) removeRecycle(id string) error {
	if err := os.RemoveAll(s.SysPath(RecycleDir, id)); err != nil {
		return err
	}
	return s.deleteRecycleMeta(id)
}
