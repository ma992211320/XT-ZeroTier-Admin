package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// migrateLegacy 在首次打开时把旧 JSON 元数据导入 meta.db。
// migrated=1 之后不再读取这些文件，避免备份里的旧数据盖掉新库。
func (s *Store) migrateLegacy() error {
	flag, err := s.metaGet("migrated")
	if err != nil {
		return err
	}
	if flag == "1" {
		return nil
	}
	cfg, err := s.readLegacyConfig()
	if err != nil {
		return err
	}
	normalizeSettings(&cfg.Settings)
	migrateConfig(cfg)
	migrateShareSort(cfg)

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
	if err := writeConfig(tx, cfg); err != nil {
		return err
	}
	if err := s.importLegacyTasks(tx); err != nil {
		return err
	}
	if err := s.importLegacyLocks(tx); err != nil {
		return err
	}
	if err := s.importLegacyUploads(tx); err != nil {
		return err
	}
	if err := s.importLegacyRecycle(tx); err != nil {
		return err
	}
	if err := metaSet(tx, "migrated", "1"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	s.archiveLegacy()
	return nil
}

func (s *Store) readLegacyConfig() (*Config, error) {
	b, err := os.ReadFile(s.configPath())
	if errors.Is(err, os.ErrNotExist) {
		return defaultConfig(), nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("config.json 解析失败（文件可能损坏）: %w", err)
	}
	if c.Devices == nil {
		c.Devices = map[string]*Device{}
	}
	for id, d := range c.Devices {
		if d != nil && d.ID == "" {
			d.ID = id
		}
	}
	return &c, nil
}

func (s *Store) importLegacyTasks(tx sqlExec) error {
	dir := s.SysPath(TasksDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		log.Printf("跳过任务目录 %s: %v", dir, err)
		return nil
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !validTaskProjectID(id) {
			log.Printf("跳过无法识别的任务文件 %s", name)
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			log.Printf("跳过任务文件 %s: %v", name, err)
			continue
		}
		var t ProjectTasks
		if err := json.Unmarshal(b, &t); err != nil {
			log.Printf("跳过损坏的任务文件 %s: %v", name, err)
			continue
		}
		if err := upsertTask(tx, id, &t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) importLegacyLocks(tx sqlExec) error {
	b, err := os.ReadFile(s.driveLocksPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		log.Printf("跳过网盘锁文件: %v", err)
		return nil
	}
	var f driveLocksFile
	if err := json.Unmarshal(b, &f); err != nil {
		log.Printf("跳过损坏的网盘锁文件: %v", err)
		return nil
	}
	for _, l := range f.Locks {
		if l.Path == "" || l.AccountID <= 0 {
			log.Printf("跳过无效网盘锁 %q", l.Path)
			continue
		}
		if err := insertDriveLock(tx, l); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) importLegacyUploads(tx sqlExec) error {
	dir := s.SysPath(QuarantDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		log.Printf("跳过隔离区 %s: %v", dir, err)
		return nil
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "已拦截" {
			continue
		}
		path := filepath.Join(dir, e.Name(), "meta.json")
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			log.Printf("跳过上传会话 %s: %v", e.Name(), err)
			continue
		}
		var m uploadMeta
		if err := json.Unmarshal(b, &m); err != nil {
			log.Printf("跳过损坏的上传会话 %s: %v", e.Name(), err)
			continue
		}
		if m.ID == "" {
			m.ID = e.Name()
		}
		if _, err := SanitizeName(m.ID); err != nil {
			log.Printf("跳过上传会话 %s: %v", e.Name(), err)
			continue
		}
		if err := upsertUpload(tx, m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) importLegacyRecycle(tx sqlExec) error {
	dir := s.SysPath(RecycleDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		log.Printf("跳过回收站 %s: %v", dir, err)
		return nil
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := SanitizeName(e.Name()); err != nil {
			log.Printf("跳过回收站条目 %s: %v", e.Name(), err)
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "meta.json"))
		if err != nil {
			log.Printf("跳过回收站条目 %s: %v", e.Name(), err)
			continue
		}
		var m recycleMeta
		if err := json.Unmarshal(b, &m); err != nil {
			log.Printf("跳过损坏的回收站条目 %s: %v", e.Name(), err)
			continue
		}
		if m.ID == "" {
			m.ID = e.Name()
		}
		taskBody := ""
		tb, err := os.ReadFile(filepath.Join(dir, e.Name(), taskRecycled))
		if err == nil {
			var t ProjectTasks
			if json.Unmarshal(tb, &t) == nil {
				if raw, err := json.Marshal(&t); err == nil {
					taskBody = string(raw)
				}
			} else {
				log.Printf("跳过回收站里损坏的任务 %s", e.Name())
			}
		}
		if err := insertRecycle(tx, m, taskBody); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) archiveLegacy() {
	renameAside(s.configPath(), s.configPath()+".bak")
	renameAside(s.SysPath(TasksDir), s.SysPath(TasksDir+".bak"))
	renameAside(s.driveLocksPath(), s.driveLocksPath()+".bak")
}

func renameAside(src, dst string) {
	if _, err := os.Stat(src); err != nil {
		return
	}
	if _, err := os.Stat(dst); err == nil {
		dst = dst + "." + time.Now().Format("20060102150405")
	}
	if err := os.Rename(src, dst); err != nil {
		log.Printf("迁移留档失败 %s -> %s: %v", src, dst, err)
	}
}
