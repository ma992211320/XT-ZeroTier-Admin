package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  network_id TEXT NOT NULL DEFAULT '',
  server_name TEXT NOT NULL DEFAULT '',
  api_port INTEGER NOT NULL,
  discovery_port INTEGER NOT NULL,
  keep_versions INTEGER NOT NULL,
  recycle_days INTEGER NOT NULL,
  configured INTEGER NOT NULL,
  scan_uploads INTEGER NOT NULL,
  enable_cfa INTEGER NOT NULL,
  panel_base TEXT NOT NULL DEFAULT '',
  panel_token TEXT NOT NULL DEFAULT '',
  drive_quota INTEGER NOT NULL,
  drive_quota_by_account TEXT NOT NULL DEFAULT 'null',
  drive_disabled INTEGER NOT NULL,
  owner_account_id INTEGER NOT NULL,
  owner_account_name TEXT NOT NULL DEFAULT '',
  deputy_account_ids TEXT NOT NULL DEFAULT 'null'
);
CREATE TABLE IF NOT EXISTS shares (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  dir TEXT NOT NULL,
  categories TEXT NOT NULL,
  types TEXT NOT NULL,
  keep_ver INTEGER NOT NULL,
  no_create INTEGER NOT NULL,
  kind TEXT NOT NULL,
  external_path TEXT NOT NULL,
  sort INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  ord INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS projects (
  id TEXT PRIMARY KEY,
  share_id TEXT NOT NULL,
  name TEXT NOT NULL,
  dir TEXT NOT NULL,
  type TEXT NOT NULL,
  categories TEXT NOT NULL,
  created_by TEXT NOT NULL,
  created_by_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  ord INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS devices (
  id TEXT PRIMARY KEY,
  machine TEXT NOT NULL,
  user_name TEXT NOT NULL,
  ip TEXT NOT NULL,
  display_name TEXT NOT NULL,
  account_name TEXT NOT NULL,
  account_id INTEGER NOT NULL,
  account_verified_until INTEGER NOT NULL,
  token_hash TEXT NOT NULL,
  status TEXT NOT NULL,
  admin INTEGER NOT NULL,
  note TEXT NOT NULL,
  remark TEXT NOT NULL DEFAULT '{}',
  zerotier_node_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  perms_updated_by TEXT NOT NULL,
  perms_updated_at TEXT NOT NULL,
  client_version TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS device_perms (
  device_id TEXT NOT NULL,
  share_id TEXT NOT NULL,
  can_download INTEGER NOT NULL,
  can_upload INTEGER NOT NULL,
  can_delete INTEGER NOT NULL,
  can_move INTEGER NOT NULL,
  can_cloud INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (device_id, share_id),
  FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS tasks (
  project_id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  updated_by TEXT NOT NULL,
  body TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS drive_locks (
  account_id INTEGER NOT NULL,
  path TEXT NOT NULL,
  device_id TEXT NOT NULL,
  machine TEXT NOT NULL,
  name TEXT NOT NULL,
  last_beat TEXT NOT NULL,
  PRIMARY KEY (account_id, path)
);
CREATE TABLE IF NOT EXISTS upload_sessions (
  id TEXT PRIMARY KEY,
  share_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  category TEXT NOT NULL,
  name TEXT NOT NULL,
  size INTEGER NOT NULL,
  chunks INTEGER NOT NULL,
  device_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  kind TEXT NOT NULL,
  scan_path TEXT NOT NULL,
  rel_dir TEXT NOT NULL,
  account_id INTEGER NOT NULL,
  drive_rel TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS recycle_items (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  where_path TEXT NOT NULL,
  is_dir INTEGER NOT NULL,
  size INTEGER NOT NULL,
  deleted_at TEXT NOT NULL,
  deleted_by TEXT NOT NULL,
  deleted_dev TEXT NOT NULL,
  type TEXT NOT NULL,
  task_body TEXT NOT NULL DEFAULT ''
);
`

func (s *Store) dbPath() string { return s.SysPath(DBFile) }

// SQLiteFileURI escapes filesystem paths, including Windows drive roots, for SQLite connections.
func SQLiteFileURI(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	parts := strings.Split(filepath.ToSlash(abs), "/")
	for i, part := range parts {
		parts[i] = escapeDSNSeg(part)
	}
	return "file:" + strings.Join(parts, "/"), nil
}

func sqliteDSN(path string) (string, error) {
	uri, err := SQLiteFileURI(path)
	if err != nil {
		return "", err
	}
	return uri + "?mode=rwc&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)", nil
}

func escapeDSNSeg(seg string) string {
	if len(seg) == 2 && seg[1] == ':' && isASCIILetter(seg[0]) {
		return seg
	}
	return url.PathEscape(seg)
}

func isASCIILetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func (s *Store) openDB() error {
	if s.db != nil {
		return nil
	}
	dsn, err := sqliteDSN(s.dbPath())
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return databaseOpenError(s.dbPath(), err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return databaseOpenError(s.dbPath(), err)
	}
	s.db = db
	return nil
}

// databaseOpenError 在 SQLite 丢失 Windows 原生错误时补充实际文件访问结果。
// 只打开已有数据库，不写入内容；目录写入检测使用独立临时文件。
func databaseOpenError(path string, cause error) error {
	var code interface{ Code() int }
	if !errors.As(cause, &code) || code.Code()&0xff != 14 { // SQLITE_CANTOPEN
		return fmt.Errorf("打开 meta.db 失败（%s）: %w", path, cause)
	}
	var notes []string
	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		f, err := os.OpenFile(file, os.O_RDWR, 0)
		if err == nil {
			_ = f.Close()
			notes = append(notes, filepath.Base(file)+" 可读写")
		} else if file == path || !errors.Is(err, os.ErrNotExist) {
			notes = append(notes, "文件访问: "+err.Error())
		}
	}
	probe, err := os.CreateTemp(filepath.Dir(path), ".storage-access-*")
	if err != nil {
		notes = append(notes, "数据库目录写入: "+err.Error())
	} else {
		name := probe.Name()
		_ = probe.Close()
		if err := os.Remove(name); err != nil {
			notes = append(notes, "目录临时文件清理: "+err.Error())
		} else {
			notes = append(notes, "数据库目录可创建和删除临时文件")
		}
	}
	return fmt.Errorf("无法打开数据库（%s，SQLite 错误码 14）；%s。请检查服务账户对 _系统、meta.db 及其 WAL/SHM 文件的权限、加密属性和安全软件拦截。原始错误: %w", path, strings.Join(notes, "；"), cause)
}

// Close 关闭元数据库。重复调用没有副作用。
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	if s.catCancel != nil {
		s.catCancel()
	}
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *Store) ensureSchema() error {
	for _, stmt := range strings.Split(schemaSQL, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("初始化 meta.db 失败: %w", err)
		}
	}
	_, err := s.db.Exec(`INSERT INTO meta(key, value) VALUES('schema_version', '1') ON CONFLICT(key) DO NOTHING`)
	if err != nil {
		return fmt.Errorf("初始化 meta.db 失败: %w", err)
	}
	// 补齐老库缺少的设备和权限字段。
	for _, c := range []struct{ table, col, def string }{
		{"device_perms", "can_cloud", "INTEGER NOT NULL DEFAULT 0"},
		{"devices", "client_version", "TEXT NOT NULL DEFAULT ''"},
		{"devices", "remark", "TEXT NOT NULL DEFAULT '{}'"},
		{"devices", "zerotier_node_id", "TEXT NOT NULL DEFAULT ''"},
	} {
		ok, err := s.hasColumn(c.table, c.col)
		if err != nil {
			return fmt.Errorf("初始化 meta.db 失败: %w", err)
		}
		if !ok {
			if _, err := s.db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.col + ` ` + c.def); err != nil {
				return fmt.Errorf("初始化 meta.db 失败: %w", err)
			}
		}
	}
	return nil
}

func (s *Store) hasColumn(table, col string) (bool, error) {
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) persistConfig(c *Config) error {
	if s.db == nil {
		return errors.New("数据库未打开")
	}
	if c == nil {
		return errors.New("没有可保存的配置")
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
	if err := writeConfig(tx, c); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

type sqlExec interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func writeConfig(tx *sql.Tx, c *Config) error {
	if c.Devices == nil {
		c.Devices = map[string]*Device{}
	}
	if c.Version == 0 {
		c.Version = ConfigVersion
	}
	if err := metaSet(tx, "config_version", strconv.Itoa(c.Version)); err != nil {
		return err
	}
	st := c.Settings
	// 后加的开关放 meta，免得改 settings 表结构
	if err := metaSet(tx, "no_auto_update", strconv.Itoa(b2i(st.NoAutoUpdate))); err != nil {
		return err
	}
	if err := metaSet(tx, "lan_direct_off", strconv.Itoa(b2i(st.LANDirectOff))); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO settings(
		id, network_id, server_name, api_port, discovery_port, keep_versions, recycle_days,
		configured, scan_uploads, enable_cfa, panel_base, panel_token, drive_quota,
		drive_quota_by_account, drive_disabled, owner_account_id, owner_account_name, deputy_account_ids
	) VALUES(1,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		network_id=excluded.network_id, server_name=excluded.server_name, api_port=excluded.api_port,
		discovery_port=excluded.discovery_port, keep_versions=excluded.keep_versions, recycle_days=excluded.recycle_days,
		configured=excluded.configured, scan_uploads=excluded.scan_uploads, enable_cfa=excluded.enable_cfa,
		panel_base=excluded.panel_base, panel_token=excluded.panel_token, drive_quota=excluded.drive_quota,
		drive_quota_by_account=excluded.drive_quota_by_account, drive_disabled=excluded.drive_disabled,
		owner_account_id=excluded.owner_account_id, owner_account_name=excluded.owner_account_name,
		deputy_account_ids=excluded.deputy_account_ids`,
		st.NetworkID, st.ServerName, st.APIPort, st.DiscoveryPort, st.KeepVersions, st.RecycleDays,
		b2i(st.Configured), b2i(st.ScanUploads), b2i(st.EnableCFA), st.PanelBase, st.PanelToken, st.DriveQuota,
		mustJSON(st.DriveQuotaByAccount), b2i(st.DriveDisabled), st.OwnerAccountID, st.OwnerAccountName, mustJSON(st.DeputyAccountIDs),
	)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM device_perms`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM devices`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM projects`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM shares`); err != nil {
		return err
	}
	for i, sh := range c.Shares {
		if sh == nil {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO shares(
			id, name, dir, categories, types, keep_ver, no_create, kind, external_path, sort, created_at, ord
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			sh.ID, sh.Name, sh.Dir, mustJSON(sh.Categories), mustJSON(sh.Types), sh.KeepVer, b2i(sh.NoCreate),
			sh.Kind, sh.ExternalPath, sh.Sort, sh.CreatedAt, i,
		); err != nil {
			return err
		}
	}
	for i, p := range c.Projects {
		if p == nil {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO projects(
			id, share_id, name, dir, type, categories, created_by, created_by_id, created_at, ord
		) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			p.ID, p.ShareID, p.Name, p.Dir, p.Type, mustJSON(p.Categories), p.CreatedBy, p.CreatedByID, p.CreatedAt, i,
		); err != nil {
			return err
		}
	}
	for id, d := range c.Devices {
		if d == nil {
			continue
		}
		if d.ID == "" {
			d.ID = id
		}
		if _, err := tx.Exec(`INSERT INTO devices(
			id, machine, user_name, ip, display_name, account_name, account_id, account_verified_until,
			token_hash, status, admin, note, created_at, last_seen_at, perms_updated_by, perms_updated_at,
			client_version, remark, zerotier_node_id
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			d.ID, d.Machine, d.User, d.IP, d.DisplayName, d.AccountName, d.AccountID, d.AccountVerifiedUntil,
			d.TokenHash, d.Status, b2i(d.Admin), d.Note, d.CreatedAt, d.LastSeenAt, d.PermsUpdatedBy, d.PermsUpdatedAt,
			d.ClientVersion, mustJSON(d.Remark), d.ZeroTierNodeID,
		); err != nil {
			return err
		}
		for shareID, p := range d.Perms {
			if _, err := tx.Exec(`INSERT INTO device_perms(device_id, share_id, can_download, can_upload, can_delete, can_move, can_cloud) VALUES(?,?,?,?,?,?,?)`,
				d.ID, shareID, b2i(p.Download), b2i(p.Upload), b2i(p.Delete), b2i(p.Move), b2i(p.Cloud),
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) readConfig() (*Config, error) {
	c := &Config{Devices: map[string]*Device{}}
	ver, err := s.metaGet("config_version")
	if err != nil {
		return nil, err
	}
	if ver == "" {
		c.Version = ConfigVersion
	} else {
		n, err := strconv.Atoi(ver)
		if err != nil {
			return nil, fmt.Errorf("meta.db 版本号损坏: %w", err)
		}
		c.Version = n
	}
	var configured, scanUploads, enableCFA, driveDisabled int
	var quotaJSON, deputyJSON string
	err = s.db.QueryRow(`SELECT network_id, server_name, api_port, discovery_port, keep_versions, recycle_days,
		configured, scan_uploads, enable_cfa, panel_base, panel_token, drive_quota, drive_quota_by_account,
		drive_disabled, owner_account_id, owner_account_name, deputy_account_ids FROM settings WHERE id=1`).Scan(
		&c.Settings.NetworkID, &c.Settings.ServerName, &c.Settings.APIPort, &c.Settings.DiscoveryPort,
		&c.Settings.KeepVersions, &c.Settings.RecycleDays, &configured, &scanUploads, &enableCFA,
		&c.Settings.PanelBase, &c.Settings.PanelToken, &c.Settings.DriveQuota, &quotaJSON,
		&driveDisabled, &c.Settings.OwnerAccountID, &c.Settings.OwnerAccountName, &deputyJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("meta.db 缺少设置")
	}
	if err != nil {
		return nil, err
	}
	c.Settings.Configured = configured != 0
	c.Settings.ScanUploads = scanUploads != 0
	c.Settings.EnableCFA = enableCFA != 0
	c.Settings.DriveDisabled = driveDisabled != 0
	if err := parseJSON(quotaJSON, &c.Settings.DriveQuotaByAccount); err != nil {
		return nil, fmt.Errorf("网盘配额损坏: %w", err)
	}
	if err := parseJSON(deputyJSON, &c.Settings.DeputyAccountIDs); err != nil {
		return nil, fmt.Errorf("副管理员列表损坏: %w", err)
	}
	if v, err := s.metaGet("no_auto_update"); err != nil {
		return nil, err
	} else {
		c.Settings.NoAutoUpdate = v == "1"
	}
	if v, err := s.metaGet("lan_direct_off"); err != nil {
		return nil, err
	} else {
		c.Settings.LANDirectOff = v == "1"
	}

	shares, err := s.readShares()
	if err != nil {
		return nil, err
	}
	c.Shares = shares
	projects, err := s.readProjects()
	if err != nil {
		return nil, err
	}
	c.Projects = projects
	devices, err := s.readDevices()
	if err != nil {
		return nil, err
	}
	c.Devices = devices
	return c, nil
}

func (s *Store) readShares() ([]*Share, error) {
	rows, err := s.db.Query(`SELECT id, name, dir, categories, types, keep_ver, no_create, kind, external_path, sort, created_at FROM shares ORDER BY ord, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Share
	for rows.Next() {
		sh := &Share{}
		var cats, types string
		var noCreate int
		if err := rows.Scan(&sh.ID, &sh.Name, &sh.Dir, &cats, &types, &sh.KeepVer, &noCreate, &sh.Kind, &sh.ExternalPath, &sh.Sort, &sh.CreatedAt); err != nil {
			return nil, err
		}
		sh.NoCreate = noCreate != 0
		if err := parseJSON(cats, &sh.Categories); err != nil {
			return nil, fmt.Errorf("共享 %s 分类损坏: %w", sh.ID, err)
		}
		if err := parseJSON(types, &sh.Types); err != nil {
			return nil, fmt.Errorf("共享 %s 类型损坏: %w", sh.ID, err)
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *Store) readProjects() ([]*Project, error) {
	rows, err := s.db.Query(`SELECT id, share_id, name, dir, type, categories, created_by, created_by_id, created_at FROM projects ORDER BY ord, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Project
	for rows.Next() {
		p := &Project{}
		var cats string
		if err := rows.Scan(&p.ID, &p.ShareID, &p.Name, &p.Dir, &p.Type, &cats, &p.CreatedBy, &p.CreatedByID, &p.CreatedAt); err != nil {
			return nil, err
		}
		if err := parseJSON(cats, &p.Categories); err != nil {
			return nil, fmt.Errorf("项目 %s 分类损坏: %w", p.ID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) readDevices() (map[string]*Device, error) {
	rows, err := s.db.Query(`SELECT id, machine, user_name, ip, display_name, account_name, account_id, account_verified_until,
		token_hash, status, admin, note, created_at, last_seen_at, perms_updated_by, perms_updated_at,
		client_version, remark, zerotier_node_id FROM devices`)
	if err != nil {
		return nil, err
	}
	devices := map[string]*Device{}
	for rows.Next() {
		d := &Device{Perms: map[string]Perm{}}
		var admin int
		var remarkJSON string
		if err := rows.Scan(&d.ID, &d.Machine, &d.User, &d.IP, &d.DisplayName, &d.AccountName, &d.AccountID, &d.AccountVerifiedUntil,
			&d.TokenHash, &d.Status, &admin, &d.Note, &d.CreatedAt, &d.LastSeenAt, &d.PermsUpdatedBy, &d.PermsUpdatedAt,
			&d.ClientVersion, &remarkJSON, &d.ZeroTierNodeID); err != nil {
			rows.Close()
			return nil, err
		}
		if err := parseJSON(remarkJSON, &d.Remark); err != nil {
			rows.Close()
			return nil, fmt.Errorf("设备 %s 备注损坏: %w", d.ID, err)
		}
		d.Admin = admin != 0
		devices[d.ID] = d
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	permRows, err := s.db.Query(`SELECT device_id, share_id, can_download, can_upload, can_delete, can_move, can_cloud FROM device_perms`)
	if err != nil {
		return nil, err
	}
	defer permRows.Close()
	for permRows.Next() {
		var deviceID, shareID string
		var down, up, del, move, cloud int
		if err := permRows.Scan(&deviceID, &shareID, &down, &up, &del, &move, &cloud); err != nil {
			return nil, err
		}
		d := devices[deviceID]
		if d == nil {
			continue
		}
		if d.Perms == nil {
			d.Perms = map[string]Perm{}
		}
		d.Perms[shareID] = Perm{Download: down != 0, Upload: up != 0, Delete: del != 0, Move: move != 0, Cloud: cloud != 0}
	}
	return devices, permRows.Err()
}

func (s *Store) metaGet(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func metaSet(ex sqlExec, key, value string) error {
	_, err := ex.Exec(`INSERT INTO meta(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func b2i(v bool) int {
	if v {
		return 1
	}
	return 0
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func parseJSON(s string, dest any) error {
	if s == "" || s == "null" {
		return nil
	}
	return json.Unmarshal([]byte(s), dest)
}
