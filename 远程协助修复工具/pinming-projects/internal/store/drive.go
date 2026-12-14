package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 网盘：按本站账号隔离的个人目录，与项目共享分开。
// 当前文件在 _系统/网盘/<accountId>/；覆盖进版本库；删除进独立回收站。
const (
	KindDrive         = "drive"
	DriveKeepVersions = 4
	DefaultDriveQuota = int64(10) << 30
	DriveQuotaMin     = int64(100) << 20
	DriveQuotaMax     = int64(10) << 40
)

var (
	// ErrDriveNoAccount 设备还没上报本站账号。
	ErrDriveNoAccount = errors.New("请先登录本站账号后再使用网盘；已登录仍提示的，请把用户端升级到最新版")
	// ErrDriveQuota 当前文件合计超过该账号配额。
	ErrDriveQuota = errors.New("网盘已超过配额")
	// ErrDriveLocked 他设备占锁。
	ErrDriveLocked = errors.New("该文件正在另一台设备上编辑")
	// ErrDriveJunk 临时/系统垃圾文件。
	ErrDriveJunk = errors.New("该文件是临时文件，不能同步")
	// ErrDrivePath 相对路径不合法。
	ErrDrivePath = errors.New("网盘路径不合法")
	// ErrDriveDisabled 储存端已关闭全站个人网盘。
	ErrDriveDisabled = errors.New("储存端已关闭个人网盘")
)

// DriveFile 清单里的一个当前文件或目录。
type DriveFile struct {
	Path   string
	Size   int64
	SHA256 string
	MTime  string
	IsDir  bool
	Lock   *DriveLock
}

// DriveUsage 单用户占用。
type DriveUsage struct {
	AccountID    int
	Name         string
	FileCount    int
	CurrentBytes int64
	VersionBytes int64
	RecycleBytes int64
	Quota        int64
	Locks        []DriveLock
}

// DriveOverview 管理页汇总。
type DriveOverview struct {
	Quota int64
	Users []DriveUsage
}

type driveHashEntry struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
	Hash  string `json:"hash"`
}

// IsDriveJunk 资源管理器 / Office 临时文件，不同步、不落盘。
func IsDriveJunk(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return true
	}
	lower := strings.ToLower(n)
	switch lower {
	case "desktop.ini", "thumbs.db", "ehthumbs.db", ".ds_store",
		"folder.jpg", "folder.gif", "autorun.inf":
		return true
	}
	if strings.HasPrefix(n, "~$") || strings.HasPrefix(n, ".~") {
		return true
	}
	if strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ":zone.identifier") {
		return true
	}
	return false
}

// IsOfficeName Word / Excel / PPT，打开时占锁。
func IsOfficeName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx":
		return true
	default:
		return false
	}
}

func (s *Store) driveRoot() string { return s.SysPath(DriveDir) }

func driveAccountKey(accountID int) (string, error) {
	if accountID <= 0 {
		return "", ErrDriveNoAccount
	}
	return strconv.Itoa(accountID), nil
}

func (s *Store) driveAccountDir(accountID int) (string, error) {
	key, err := driveAccountKey(accountID)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.driveRoot(), key), nil
}

// DriveAbs 把账号 + 相对路径解析成绝对路径，并返回规范化相对路径。
func (s *Store) DriveAbs(accountID int, rel string) (string, string, error) {
	parts, err := SplitRel(rel)
	if err != nil || len(parts) == 0 {
		return "", "", ErrDrivePath
	}
	name := parts[len(parts)-1]
	if IsDriveJunk(name) {
		return "", "", ErrDriveJunk
	}
	root, err := s.driveAccountDir(accountID)
	if err != nil {
		return "", "", err
	}
	full, err := SafeJoin(root, parts...)
	if err != nil {
		return "", "", ErrDrivePath
	}
	return full, strings.Join(parts, "/"), nil
}

func (s *Store) ensureDriveAccount(accountID int) (string, error) {
	dir, err := s.driveAccountDir(accountID)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// ListDrive 列出某账号当前文件（含哈希与锁）。
func (s *Store) ListDrive(accountID int) ([]DriveFile, error) {
	s.PurgeStaleDriveLocks()
	root, err := s.ensureDriveAccount(accountID)
	if err != nil {
		return nil, err
	}
	cache := s.loadDriveHashCache(accountID)
	changed := false
	locks := s.driveLockMap(accountID)
	var out []DriveFile
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if IsDriveJunk(d.Name()) {
				return filepath.SkipDir
			}
			if p == root {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			norm, err := NormRel(rel)
			if err != nil || norm == "" {
				return nil
			}
			item := DriveFile{Path: norm, IsDir: true}
			if fi, e := d.Info(); e == nil {
				item.MTime = fi.ModTime().Format(TimeFormat)
			}
			out = append(out, item)
			return nil
		}
		if IsDriveJunk(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		norm, err := NormRel(rel)
		if err != nil || norm == "" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		hash, hit := cacheLookup(cache, norm, fi)
		if !hit {
			hash, err = fileSHA256(p)
			if err != nil {
				return nil
			}
			cache[norm] = driveHashEntry{Size: fi.Size(), MTime: fi.ModTime().UnixNano(), Hash: hash}
			changed = true
		}
		item := DriveFile{
			Path:   norm,
			Size:   fi.Size(),
			SHA256: hash,
			MTime:  fi.ModTime().Format(TimeFormat),
		}
		if lk, ok := locks[norm]; ok {
			cp := lk
			item.Lock = &cp
		}
		out = append(out, item)
		return nil
	})
	if changed {
		s.saveDriveHashCache(accountID, cache)
	}
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []DriveFile{}
	}
	return out, nil
}

func cacheLookup(cache map[string]driveHashEntry, rel string, fi os.FileInfo) (string, bool) {
	e, ok := cache[rel]
	if !ok || e.Size != fi.Size() || e.MTime != fi.ModTime().UnixNano() || e.Hash == "" {
		return "", false
	}
	return e.Hash, true
}

func (s *Store) driveCachePath(accountID int) string {
	key, _ := driveAccountKey(accountID)
	return s.SysPath(DriveDir, DriveCacheDir, key+".json")
}

func (s *Store) loadDriveHashCache(accountID int) map[string]driveHashEntry {
	s.driveCacheMu.Lock()
	defer s.driveCacheMu.Unlock()
	out := map[string]driveHashEntry{}
	b, err := os.ReadFile(s.driveCachePath(accountID))
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]driveHashEntry{}
	}
	return out
}

func (s *Store) saveDriveHashCache(accountID int, cache map[string]driveHashEntry) {
	s.driveCacheMu.Lock()
	defer s.driveCacheMu.Unlock()
	dir := s.SysPath(DriveDir, DriveCacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	b, err := json.Marshal(cache)
	if err != nil {
		return
	}
	tmp := s.driveCachePath(accountID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, s.driveCachePath(accountID))
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// DriveCurrentBytes 当前文件合计（不含版本库、回收站）。
func (s *Store) DriveCurrentBytes(accountID int) (int64, int, error) {
	root, err := s.driveAccountDir(accountID)
	if err != nil {
		return 0, 0, err
	}
	st, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	if !st.IsDir() {
		return 0, 0, nil
	}
	var bytes int64
	var files int
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if IsDriveJunk(d.Name()) {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			bytes += fi.Size()
			files++
		}
		return nil
	})
	return bytes, files, nil
}

func dirBytes(root string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			n += fi.Size()
		}
		return nil
	})
	return n
}

func (s *Store) checkDriveQuota(accountID int, add, replace int64) error {
	used, _, err := s.DriveCurrentBytes(accountID)
	if err != nil {
		return err
	}
	next := used - replace + add
	if next < 0 {
		next = add
	}
	limit := s.DriveQuotaFor(accountID)
	if next > limit {
		return fmt.Errorf("%w（已用 %s / 上限 %s）", ErrDriveQuota, fmtDriveBytes(used), fmtDriveBytes(limit))
	}
	return nil
}

// DriveQuotaFor 某账号的实际上限：覆盖 → 默认 → 10 GB。
func (s *Store) DriveQuotaFor(accountID int) int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.driveQuotaForLocked(accountID)
}

func (s *Store) driveQuotaForLocked(accountID int) int64 {
	if accountID > 0 && s.cfg.Settings.DriveQuotaByAccount != nil {
		if q := s.cfg.Settings.DriveQuotaByAccount[strconv.Itoa(accountID)]; q > 0 && q <= DriveQuotaMax {
			return q
		}
	}
	return normalizeDriveQuota(s.cfg.Settings.DriveQuota)
}

func normalizeDriveQuota(q int64) int64 {
	if q <= 0 || q > DriveQuotaMax {
		return DefaultDriveQuota
	}
	return q
}

// DriveQuotaBytesFromGB 把界面上的 GB 转成字节。
func DriveQuotaBytesFromGB(gb float64) (int64, error) {
	if gb <= 0 {
		return 0, errors.New("配额须大于 0")
	}
	n := int64(gb*float64(1<<30) + 0.5)
	if n < DriveQuotaMin || n > DriveQuotaMax {
		return 0, fmt.Errorf("配额须在 100 MB 到 10 TB 之间")
	}
	return n, nil
}

// SetDriveQuota 改默认或某账号覆盖。accountID<=0 改默认；clear 为真则取消覆盖。
func (s *Store) SetDriveQuota(accountID int, quotaBytes int64, clear bool) error {
	if accountID > 0 && clear {
		return s.UpdateSettings(func(st *Settings) {
			if st.DriveQuotaByAccount != nil {
				delete(st.DriveQuotaByAccount, strconv.Itoa(accountID))
			}
		})
	}
	if quotaBytes < DriveQuotaMin || quotaBytes > DriveQuotaMax {
		return fmt.Errorf("配额须在 100 MB 到 10 TB 之间")
	}
	return s.UpdateSettings(func(st *Settings) {
		if accountID <= 0 {
			st.DriveQuota = quotaBytes
			return
		}
		if st.DriveQuotaByAccount == nil {
			st.DriveQuotaByAccount = map[string]int64{}
		}
		st.DriveQuotaByAccount[strconv.Itoa(accountID)] = quotaBytes
	})
}

func fmtDriveBytes(n int64) string {
	const gb = 1 << 30
	const mb = 1 << 20
	if n >= gb && n%gb == 0 {
		return fmt.Sprintf("%d GB", n/gb)
	}
	if n >= gb {
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	}
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	return fmt.Sprintf("%d B", n)
}

// InitDriveUpload 开网盘上传会话。overwrite 时按覆盖后净增量核配额。
func (s *Store) InitDriveUpload(deviceID string, accountID int, rel string, size int64) (id string, chunks int, received []int, err error) {
	id, chunks, received, _, err = s.InitDriveUploadSum(deviceID, accountID, rel, size, "")
	return id, chunks, received, err
}

// InitDriveUploadSum 同 InitDriveUpload。sum 与落点内容一致时 skipped 为真。
func (s *Store) InitDriveUploadSum(deviceID string, accountID int, rel string, size int64, sum string) (id string, chunks int, received []int, skipped bool, err error) {
	if size < 0 {
		return "", 0, nil, false, errors.New("文件大小非法")
	}
	dest, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return "", 0, nil, false, err
	}
	s.PurgeStaleDriveLocks()
	if lk, ok := s.lookupDriveLock(accountID, norm); ok && lk.DeviceID != deviceID {
		return "", 0, nil, false, errLockedBy(lk)
	}
	if destUnchanged(dest, size, sum) {
		return "", 0, nil, true, nil
	}
	var replace int64
	if fi, e := os.Stat(dest); e == nil && !fi.IsDir() {
		replace = fi.Size()
	}
	if err := s.checkDriveQuota(accountID, size, replace); err != nil {
		return "", 0, nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", 0, nil, false, err
	}

	chunks = int((size + ChunkSize - 1) / ChunkSize)
	if chunks == 0 {
		chunks = 1
	}
	if chunks > MaxChunks {
		return "", 0, nil, false, fmt.Errorf("文件过大（超过 %d GiB）", int64(MaxChunks)*ChunkSize>>30)
	}

	id = sessionKey(deviceID, uploadKeyAt(KindDrive, strconv.Itoa(accountID), "", norm, filepath.Base(norm), size))
	dir := s.uploadDir(id)
	if err := s.checkUploadSpace(filepath.Base(norm), size, len(s.receivedChunks(dir, chunks)), dest); err != nil {
		return "", 0, nil, false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, nil, false, err
	}
	m := uploadMeta{
		ID: id, Name: filepath.Base(norm), Size: size, Chunks: chunks,
		DeviceID: deviceID, CreatedAt: now(), Kind: KindDrive,
		AccountID: accountID, DriveRel: norm,
	}
	if err := s.writeUploadMeta(m); err != nil {
		return "", 0, nil, false, err
	}
	return id, chunks, s.receivedChunks(dir, chunks), false, nil
}

// AssembleDriveUpload 合并网盘上传，仍留在隔离区。
func (s *Store) AssembleDriveUpload(id string) (assembled, dest, rel string, accountID int, err error) {
	m, err := s.readUploadMeta(id)
	if err != nil {
		return "", "", "", 0, err
	}
	if m.Kind != KindDrive {
		return "", "", "", 0, errors.New("这不是网盘上传")
	}
	dir := s.uploadDir(id)
	unlock := s.lockDest(dir)
	assembled, err = assembleChunks(dir, m)
	unlock()
	if err != nil {
		return "", "", "", 0, err
	}

	dest, rel, err = s.DriveAbs(m.AccountID, m.DriveRel)
	if err != nil {
		return "", "", "", 0, err
	}
	if lk, ok := s.lookupDriveLock(m.AccountID, rel); ok && lk.DeviceID != m.DeviceID {
		return "", "", "", 0, errLockedBy(lk)
	}
	var replace int64
	if fi, e := os.Stat(dest); e == nil && !fi.IsDir() {
		replace = fi.Size()
	}
	if err := s.checkDriveQuota(m.AccountID, m.Size, replace); err != nil {
		return "", "", "", 0, err
	}
	return assembled, dest, rel, m.AccountID, nil
}

// CommitDriveUpload 覆盖落盘；内容变化时旧文件进网盘版本库。
func (s *Store) CommitDriveUpload(id string) (rel string, archived bool, err error) {
	assembled, dest, rel, accountID, err := s.AssembleDriveUpload(id)
	if err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", false, err
	}
	if fileExists(dest) {
		switch planOverwrite(assembled, dest) {
		case overwriteSkip:
			s.discardUpload(id)
			s.noteCatalogDrive(accountID)
			return rel, false, nil
		case overwriteArchive:
			if archived, err = s.archiveDriveExisting(accountID, rel, dest); err != nil {
				return "", false, err
			}
		default:
			if err := removeIfExists(dest); err != nil {
				return "", false, err
			}
		}
	}
	if err := os.Rename(assembled, dest); err != nil {
		if err := copyFile(assembled, dest); err != nil {
			return "", archived, err
		}
		_ = os.Remove(assembled)
	}
	s.discardUpload(id)
	s.forgetDriveHash(accountID, rel)
	s.noteCatalogDrive(accountID)
	return rel, archived, nil
}

func (s *Store) forgetDriveHash(accountID int, rel string) {
	s.forgetDriveHashPrefix(accountID, rel)
}

func (s *Store) forgetDriveHashPrefix(accountID int, rel string) {
	cache := s.loadDriveHashCache(accountID)
	for k := range cache {
		if k == rel || strings.HasPrefix(k, rel+"/") {
			delete(cache, k)
		}
	}
	s.saveDriveHashCache(accountID, cache)
}

func (s *Store) driveVersionDir(accountID int, rel string) (string, error) {
	parts, err := SplitRel(rel)
	if err != nil || len(parts) == 0 {
		return "", ErrDrivePath
	}
	key, err := driveAccountKey(accountID)
	if err != nil {
		return "", err
	}
	segs := append([]string{VersionsDir, DriveDir, key}, parts...)
	return s.SysPath(segs...), nil
}

func (s *Store) archiveDriveExisting(accountID int, rel, full string) (bool, error) {
	if _, err := os.Stat(full); err != nil {
		return false, nil
	}
	dir, err := s.driveVersionDir(accountID, rel)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	ext := filepath.Ext(rel)
	dst := filepath.Join(dir, time.Now().Format(versionStamp)+ext)
	for i := 2; fileExists(dst) && i < 100; i++ {
		dst = filepath.Join(dir, time.Now().Format(versionStamp)+"-"+itoa(i)+ext)
	}
	if err := os.Rename(full, dst); err != nil {
		return false, err
	}
	s.pruneVersions(dir, DriveKeepVersions)
	return true, nil
}

// MkdirDrive 在网盘里建相对目录（已存在则成功）。
func (s *Store) MkdirDrive(accountID int, rel string) error {
	full, _, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return err
	}
	if st, e := os.Stat(full); e == nil {
		if st.IsDir() {
			return nil
		}
		return fmt.Errorf("已有同名文件")
	}
	if err := os.MkdirAll(full, 0o755); err != nil {
		return err
	}
	s.noteCatalogDrive(accountID)
	return nil
}

// DeleteDrive 当前文件或整夹进网盘回收站。
func (s *Store) DeleteDrive(accountID int, rel, by string) error {
	full, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return ErrNotFound
	}
	s.PurgeStaleDriveLocks()
	if fi.IsDir() {
		for p, lk := range s.driveLockMap(accountID) {
			if p == norm || strings.HasPrefix(p, norm+"/") {
				return errLockedBy(lk)
			}
		}
	} else if lk, ok := s.lookupDriveLock(accountID, norm); ok {
		return errLockedBy(lk)
	}
	key, err := driveAccountKey(accountID)
	if err != nil {
		return err
	}
	id := newID()
	box := s.SysPath(DriveDir, DriveRecycleDir, key, id)
	if err := os.MkdirAll(box, 0o755); err != nil {
		return err
	}
	size := int64(0)
	if !fi.IsDir() {
		size = fi.Size()
	}
	meta := map[string]any{
		"id": id, "path": norm, "name": filepath.Base(norm),
		"size": size, "isDir": fi.IsDir(), "deletedAt": now(), "deletedBy": by,
	}
	b, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(box, "meta.json"), b, 0o600); err != nil {
		return err
	}
	payload := filepath.Join(box, "payload")
	if err := os.Rename(full, payload); err != nil {
		if fi.IsDir() {
			return err
		}
		if err := copyFile(full, payload); err != nil {
			return err
		}
		if err := os.Remove(full); err != nil {
			return err
		}
	}
	s.forgetDriveHashPrefix(accountID, norm)
	s.removeDriveLocksUnder(accountID, norm)
	s.noteCatalogDrive(accountID)
	return nil
}

// PurgeDriveRecycle 彻底清空某账号的网盘回收站，不可恢复。当前文件不受影响。
func (s *Store) PurgeDriveRecycle(accountID int) error {
	key, err := driveAccountKey(accountID)
	if err != nil {
		return err
	}
	dir := s.SysPath(DriveDir, DriveRecycleDir, key)
	_, err = os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// DriveFilePath 下载当前文件。
func (s *Store) DriveFilePath(accountID int, rel string) (string, string, error) {
	full, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return "", "", err
	}
	if !fileExists(full) {
		return "", "", ErrNotFound
	}
	return full, norm, nil
}

// ListDriveVersions 某文件历史版本，最新在前。
func (s *Store) ListDriveVersions(accountID int, rel string) ([]VersionInfo, error) {
	_, norm, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return nil, err
	}
	dir, err := s.driveVersionDir(accountID, norm)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []VersionInfo{}, nil
	}
	fileID := encodeDriveFileID(accountID, norm)
	out := make([]VersionInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, VersionInfo{
			ID:      EncodeVersionID(fileID, e.Name()),
			Name:    e.Name(),
			Size:    fi.Size(),
			SavedAt: fi.ModTime().Format(TimeFormat),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func encodeDriveFileID(accountID int, rel string) string {
	return "d" + strconv.Itoa(accountID) + "." + hex.EncodeToString([]byte(rel))
}

func decodeDriveFileID(id string) (int, string, error) {
	if !strings.HasPrefix(id, "d") {
		return 0, "", ErrBadFileID
	}
	i := strings.Index(id, ".")
	if i <= 1 {
		return 0, "", ErrBadFileID
	}
	accountID, err := strconv.Atoi(id[1:i])
	if err != nil || accountID <= 0 {
		return 0, "", ErrBadFileID
	}
	b, err := hex.DecodeString(id[i+1:])
	if err != nil || len(b) == 0 {
		return 0, "", ErrBadFileID
	}
	return accountID, string(b), nil
}

// DriveVersionPath 历史版本磁盘路径。
func (s *Store) DriveVersionPath(versionID string) (accountID int, rel, full string, err error) {
	fileID, verName, err := DecodeVersionID(versionID)
	if err != nil {
		return 0, "", "", err
	}
	accountID, rel, err = decodeDriveFileID(fileID)
	if err != nil {
		return 0, "", "", err
	}
	_, rel, err = s.DriveAbs(accountID, rel)
	if err != nil {
		return 0, "", "", err
	}
	dir, err := s.driveVersionDir(accountID, rel)
	if err != nil {
		return 0, "", "", err
	}
	full, err = SafeJoin(dir, verName)
	if err != nil {
		return 0, "", "", err
	}
	if !fileExists(full) {
		return 0, "", "", ErrNotFound
	}
	return accountID, rel, full, nil
}

// RestoreDriveVersion 把历史版本还原为当前文件。
func (s *Store) RestoreDriveVersion(versionID string) error {
	accountID, rel, verPath, err := s.DriveVersionPath(versionID)
	if err != nil {
		return err
	}
	dest, _, err := s.DriveAbs(accountID, rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if fileExists(dest) {
		if _, err := s.archiveDriveExisting(accountID, rel, dest); err != nil {
			return err
		}
	}
	if err := copyFile(verPath, dest); err != nil {
		return err
	}
	s.forgetDriveHash(accountID, rel)
	s.noteCatalogDrive(accountID)
	return nil
}

// AdminDriveOverview 每用户占用与当前锁。
func (s *Store) AdminDriveOverview() DriveOverview {
	s.PurgeStaleDriveLocks()
	names := s.driveAccountNames()
	seen := map[int]bool{}
	var users []DriveUsage

	add := func(accountID int) {
		if accountID <= 0 || seen[accountID] {
			return
		}
		seen[accountID] = true
		cur, n, _ := s.DriveCurrentBytes(accountID)
		key := strconv.Itoa(accountID)
		u := DriveUsage{
			AccountID:    accountID,
			Name:         names[accountID],
			FileCount:    n,
			CurrentBytes: cur,
			VersionBytes: dirBytes(s.SysPath(VersionsDir, DriveDir, key)),
			RecycleBytes: dirBytes(s.SysPath(DriveDir, DriveRecycleDir, key)),
			Quota:        s.DriveQuotaFor(accountID),
			Locks:        s.listDriveLocks(accountID),
		}
		if u.Locks == nil {
			u.Locks = []DriveLock{}
		}
		users = append(users, u)
	}

	if ents, err := os.ReadDir(s.driveRoot()); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			id, err := strconv.Atoi(e.Name())
			if err != nil || id <= 0 {
				continue
			}
			add(id)
		}
	}
	s.mu.RLock()
	var extra []int
	for _, d := range s.cfg.Devices {
		if d != nil && d.AccountID > 0 {
			extra = append(extra, d.AccountID)
		}
	}
	s.mu.RUnlock()
	for _, id := range extra {
		add(id)
	}
	if users == nil {
		users = []DriveUsage{}
	}
	return DriveOverview{Quota: s.DriveQuotaFor(0), Users: users}
}

func (s *Store) driveAccountNames() map[int]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[int]string{}
	for _, d := range s.cfg.Devices {
		if d == nil || d.AccountID <= 0 {
			continue
		}
		if n := d.ShownName(); n != "" && out[d.AccountID] == "" {
			out[d.AccountID] = n
		}
	}
	return out
}
