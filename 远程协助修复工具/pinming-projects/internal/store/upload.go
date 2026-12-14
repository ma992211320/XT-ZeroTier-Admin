package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ChunkSize 分块大小，必须与 proto.ChunkSize 一致（srv 包有编译期断言）。
const ChunkSize = 4 << 20

// MaxChunks 单文件最大块数，4MiB × 65536 = 256 GiB，够用且防止恶意巨值。
const MaxChunks = 65536

var (
	// ErrUploadNotFound 上传会话不存在或已过期。
	ErrUploadNotFound = errors.New("上传会话不存在或已过期，请重新上传")
	// ErrChunkRange 块序号越界。
	ErrChunkRange = errors.New("块序号越界")
	// ErrSizeMismatch 合并后大小与申报不符。
	ErrSizeMismatch = errors.New("文件大小与申报不符，可能传输中断，请重传")
)

// uploadMeta 续传会话元数据，存在 meta.db。块文件仍在隔离区会话目录里。
type uploadMeta struct {
	ID        string `json:"id"`
	ShareID   string `json:"shareId"`
	ProjectID string `json:"projectId"`
	Category  string `json:"category"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Chunks    int    `json:"chunks"`
	DeviceID  string `json:"deviceId"`
	CreatedAt string `json:"createdAt"`
	Kind      string `json:"kind,omitempty"`
	ScanPath  string `json:"scanPath,omitempty"` // 扫描共享相对目录，空为根
	RelDir    string `json:"relDir,omitempty"`   // 项目分类内相对目录，空为分类根
	AccountID int    `json:"accountId,omitempty"`
	DriveRel  string `json:"driveRel,omitempty"` // 网盘相对路径（含文件名）
}

// uploadKey 由「落点 + 大小」派生，同一个文件重传自动命中同一会话，
// 客户端不需要自己保存会话 ID，重启也能续。
func uploadKey(shareID, projectID, category, name string, size int64) string {
	return uploadKeyAt(shareID, projectID, category, "", name, size)
}

func uploadKeyAt(shareID, projectID, category, relDir, name string, size int64) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s\x1f%s\x1f%s\x1f%s\x1f%s\x1f%d",
		shareID, projectID, category, relDir, name, size)))
	return hex.EncodeToString(h[:8])
}

// sessionKey 会话 ID 再混入设备 ID：两台机器传同一路径、同大小的文件各用各的会话，
// 不会互相把块写坏；别的设备也不能凭落点推算出这台的会话 ID。
func sessionKey(deviceID, key string) string {
	if deviceID == "" {
		return key
	}
	h := sha256.Sum256([]byte(deviceID + "\x1f" + key))
	return hex.EncodeToString(h[:8])
}

// CheckUploadOwner 会话必须是这台设备开的；不是就当会话不存在，不透露别人的上传。
func (s *Store) CheckUploadOwner(id, deviceID string) error {
	m, err := s.readUploadMeta(id)
	if err != nil {
		return err
	}
	if m.DeviceID != deviceID {
		return ErrUploadNotFound
	}
	return nil
}

func (s *Store) uploadDir(id string) string { return s.SysPath(QuarantDir, id) }

func (s *Store) lockDest(path string) func() {
	key := strings.ToLower(filepath.Clean(path))
	s.destMu.Lock()
	if s.destLocks == nil {
		s.destLocks = map[string]*countedMu{}
	}
	l := s.destLocks[key]
	if l == nil {
		l = &countedMu{}
		s.destLocks[key] = l
	}
	l.n++
	s.destMu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		s.destMu.Lock()
		l.n--
		if l.n <= 0 {
			delete(s.destLocks, key)
		}
		s.destMu.Unlock()
	}
}

// destUnchanged 落点已有文件且大小、SHA256 都相同。sum 为空时不比对。
func destUnchanged(path string, size int64, sum string) bool {
	sum = strings.ToLower(strings.TrimSpace(sum))
	if sum == "" || size < 0 {
		return false
	}
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Size() != size {
		return false
	}
	h, err := fileSHA256(path)
	if err != nil {
		return false
	}
	return strings.EqualFold(h, sum)
}

// InitUpload 开一次上传（或接上未完成的那次）。
// 返回会话 ID、总块数、以及已经收到的块序号。
func (s *Store) InitUpload(deviceID, shareID, projectID, category, name string, size int64) (id string, chunks int, received []int, err error) {
	id, chunks, received, _, err = s.InitUploadAtSum(deviceID, shareID, projectID, category, "", name, size, "")
	return id, chunks, received, err
}

// InitUploadAt 开一次上传，可落到分类内相对目录。
func (s *Store) InitUploadAt(deviceID, shareID, projectID, category, relDir, name string, size int64) (id string, chunks int, received []int, err error) {
	id, chunks, received, _, err = s.InitUploadAtSum(deviceID, shareID, projectID, category, relDir, name, size, "")
	return id, chunks, received, err
}

// InitUploadAtSum 同 InitUploadAt。sum 与落点内容一致时 skipped 为真，不建会话。
func (s *Store) InitUploadAtSum(deviceID, shareID, projectID, category, relDir, name string, size int64, sum string) (id string, chunks int, received []int, skipped bool, err error) {
	if size < 0 {
		return "", 0, nil, false, errors.New("文件大小非法")
	}
	n, nerr := SanitizeName(name)
	if nerr != nil {
		return "", 0, nil, false, nerr
	}
	name = n
	rel, err := NormRel(relDir)
	if err != nil {
		return "", 0, nil, false, err
	}
	if IsActivityLog(category, rel, name) {
		return "", 0, nil, false, ErrReservedName
	}

	// 落点必须真实存在且分类合法，别等传完 4 个 G 才发现放不进去
	s.mu.RLock()
	sh, err := s.shareByIDLocked(shareID)
	if err != nil {
		s.mu.RUnlock()
		return "", 0, nil, false, err
	}
	if sh.IsScan() {
		s.mu.RUnlock()
		return "", 0, nil, false, ErrScanShare
	}
	p, err := s.projectByIDLocked(projectID)
	if err != nil {
		s.mu.RUnlock()
		return "", 0, nil, false, err
	}
	s.mu.RUnlock()
	if p.ShareID != sh.ID {
		return "", 0, nil, false, ErrNotFound
	}
	destDir, err := s.CategoryRelPath(sh, p, category, rel)
	if err != nil {
		return "", 0, nil, false, err
	}
	destPath := filepath.Join(destDir, name)
	if st, err := os.Stat(destPath); err == nil && st.IsDir() {
		return "", 0, nil, false, fmt.Errorf("已有同名文件夹「%s」", name)
	}
	if destUnchanged(destPath, size, sum) {
		return "", 0, nil, true, nil
	}
	if base, _, ok := ParseSidecar(name); ok && fileExists(filepath.Join(destDir, base)) {
		return "", 0, nil, false, fmt.Errorf("%w：请覆盖原文件「%s」", ErrReservedName, base)
	}
	if fileExists(destPath) && sidecarAtCap(destDir, name) {
		return "", 0, nil, false, sidecarLimitError(sidecarFolderLabel(category, rel), name)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", 0, nil, false, err
	}

	chunks = int((size + ChunkSize - 1) / ChunkSize)
	if chunks == 0 {
		chunks = 1 // 空文件也占一块，简化客户端逻辑
	}
	if chunks > MaxChunks {
		return "", 0, nil, false, fmt.Errorf("文件过大（超过 %d GiB）", int64(MaxChunks)*ChunkSize>>30)
	}

	id = sessionKey(deviceID, uploadKeyAt(shareID, projectID, category, rel, name, size))
	dir := s.uploadDir(id)
	if err := s.checkUploadSpace(name, size, len(s.receivedChunks(dir, chunks)), destPath); err != nil {
		return "", 0, nil, false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, nil, false, err
	}
	m := uploadMeta{
		ID: id, ShareID: shareID, ProjectID: projectID, Category: category, RelDir: rel,
		Name: name, Size: size, Chunks: chunks, DeviceID: deviceID, CreatedAt: now(),
	}
	if err := s.writeUploadMeta(m); err != nil {
		return "", 0, nil, false, err
	}
	return id, chunks, s.receivedChunks(dir, chunks), false, nil
}

// InitScanUpload 扫描共享上传：落点是绑定目录下的相对文件夹。
func (s *Store) InitScanUpload(deviceID, shareID, relDir, name string, size int64) (id string, chunks int, received []int, err error) {
	id, chunks, received, _, err = s.InitScanUploadSum(deviceID, shareID, relDir, name, size, "")
	return id, chunks, received, err
}

// InitScanUploadSum 同 InitScanUpload。sum 与落点内容一致时 skipped 为真。
func (s *Store) InitScanUploadSum(deviceID, shareID, relDir, name string, size int64, sum string) (id string, chunks int, received []int, skipped bool, err error) {
	if size < 0 {
		return "", 0, nil, false, errors.New("文件大小非法")
	}
	if _, err := SanitizeName(name); err != nil {
		return "", 0, nil, false, err
	}
	parent, sh, err := s.ResolveScan(shareID, relDir)
	if err != nil {
		return "", 0, nil, false, err
	}
	if !sh.IsScan() {
		return "", 0, nil, false, ErrNotScan
	}
	st, err := os.Stat(parent)
	if err != nil || !st.IsDir() {
		return "", 0, nil, false, ErrScanPath
	}
	if destUnchanged(filepath.Join(parent, name), size, sum) {
		return "", 0, nil, true, nil
	}

	chunks = int((size + ChunkSize - 1) / ChunkSize)
	if chunks == 0 {
		chunks = 1
	}
	if chunks > MaxChunks {
		return "", 0, nil, false, fmt.Errorf("文件过大（超过 %d GiB）", int64(MaxChunks)*ChunkSize>>30)
	}

	id = sessionKey(deviceID, uploadKey(shareID, "scan", scanSlash(relDir), name, size))
	dir := s.uploadDir(id)
	if err := s.checkUploadSpace(name, size, len(s.receivedChunks(dir, chunks)), filepath.Join(parent, name)); err != nil {
		return "", 0, nil, false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, nil, false, err
	}
	m := uploadMeta{
		ID: id, ShareID: shareID, Name: name, Size: size, Chunks: chunks,
		DeviceID: deviceID, CreatedAt: now(), Kind: ShareKindScan, ScanPath: scanSlash(relDir),
	}
	if err := s.writeUploadMeta(m); err != nil {
		return "", 0, nil, false, err
	}
	return id, chunks, s.receivedChunks(dir, chunks), false, nil
}

// receivedChunks 扫会话目录，找出已经落地且大小正确的块。
// 大小不对的块直接删掉重传，避免把半个块拼进最终文件。
func (s *Store) receivedChunks(dir string, chunks int) []int {
	out := []int{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	// 上次 done 合并到一半断了：已拼进 assembled 的块删掉了，也算收到
	done := assembledDone(dir, chunks)
	for i := 0; i < done; i++ {
		out = append(out, i)
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "c") {
			continue
		}
		var idx int
		// 只认完整块：写到一半的 c000123.part 也能被 Sscanf 解析出序号
		if _, err := fmt.Sscanf(n, "c%06d", &idx); err != nil || n != fmt.Sprintf("c%06d", idx) {
			continue
		}
		if idx < done || idx >= chunks {
			continue
		}
		out = append(out, idx)
	}
	return out
}

// UploadKind 读取上传会话类型。网盘会话为 KindDrive，项目上传为空。
func (s *Store) UploadKind(id string) (string, error) {
	m, err := s.readUploadMeta(id)
	if err != nil {
		return "", err
	}
	return m.Kind, nil
}

// WriteChunk 落一个块。先写临时文件再改名，中途断线不会留下半个块。
func (s *Store) WriteChunk(id string, index int, r io.Reader) error {
	m, err := s.readUploadMeta(id)
	if err != nil {
		return err
	}
	if index < 0 || index >= m.Chunks {
		return ErrChunkRange
	}
	// 除最后一块外都必须是整块；多读 1 字节用于检测超长
	limit := int64(ChunkSize)
	if index == m.Chunks-1 {
		limit = m.Size - int64(index)*ChunkSize
		if limit < 0 {
			limit = 0
		}
	}

	dir := s.uploadDir(id)
	tmp := filepath.Join(dir, fmt.Sprintf("c%06d.part", index))
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if err == nil {
			err = closeErr
		}
		return err
	}
	if n != limit {
		_ = os.Remove(tmp)
		return fmt.Errorf("第 %d 块大小应为 %d 字节，实收 %d 字节", index, limit, n)
	}
	return os.Rename(tmp, filepath.Join(dir, fmt.Sprintf("c%06d", index)))
}

// AssembleUpload 把所有块拼成一个完整文件，仍然留在隔离区。
// 返回合并后的路径与目标落点，供上层扫描后再决定放不放行。
func (s *Store) AssembleUpload(id string) (assembled string, ref *FileRef, err error) {
	m, err := s.readUploadMeta(id)
	if err != nil {
		return "", nil, err
	}
	dir := s.uploadDir(id)
	unlock := s.lockDest(dir) // 同一会话的 done 重试别两路同时拼
	assembled, err = assembleChunks(dir, m)
	unlock()
	if err != nil {
		return "", nil, err
	}

	if m.Kind == KindDrive {
		return "", nil, errors.New("这是网盘上传，请走网盘接口")
	}

	if m.Kind == ShareKindScan {
		destRel := joinRelName(m.ScanPath, m.Name)
		full, sh, err := s.ResolveScan(m.ShareID, destRel)
		if err != nil {
			return "", nil, err
		}
		return assembled, &FileRef{Share: sh, Name: m.Name, Path: full, ScanRel: destRel}, nil
	}

	s.mu.RLock()
	sh, e1 := s.shareByIDLocked(m.ShareID)
	p, e2 := s.projectByIDLocked(m.ProjectID)
	s.mu.RUnlock()
	if e1 != nil || e2 != nil {
		return "", nil, ErrNotFound
	}
	if sh.IsScan() {
		return "", nil, ErrScanShare
	}
	catDir, err := s.CategoryRelPath(sh, p, m.Category, m.RelDir)
	if err != nil {
		return "", nil, err
	}
	return assembled, &FileRef{
		Share: sh, Project: p, Category: m.Category, RelDir: m.RelDir, Name: m.Name,
		Path: filepath.Join(catDir, m.Name),
	}, nil
}

// overwritePlan 覆盖同名已有文件时的处置。
type overwritePlan int

const (
	overwriteSkip    overwritePlan = iota // 截断空写或内容相同：不替换
	overwriteReplace                      // 目标是空占位：替换但不进版本库
	overwriteArchive                      // 内容不同：进版本库再替换
)

func planOverwrite(assembled, dest string) overwritePlan {
	dst, err := os.Stat(dest)
	if err != nil || dst.IsDir() {
		return overwriteReplace
	}
	inSize := int64(0)
	if in, e := os.Stat(assembled); e == nil && !in.IsDir() {
		inSize = in.Size()
	}
	if inSize == 0 && dst.Size() > 0 {
		return overwriteSkip
	}
	if dst.Size() == 0 && inSize > 0 {
		return overwriteReplace
	}
	if inSize == dst.Size() {
		ah, e1 := fileSHA256(assembled)
		bh, e2 := fileSHA256(dest)
		if e1 == nil && e2 == nil && ah == bh {
			return overwriteSkip
		}
	}
	return overwriteArchive
}

func removeIfExists(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Store) finishUpload(id string, name string, archived bool) (string, bool, error) {
	s.discardUpload(id)
	return name, archived, nil
}

// CommitUpload 把隔离区里合并好的文件放进项目目录。
// overwrite=true 时先判断空文件截断与内容哈希，相同则不进版本库；
// overwrite=false 时改用「名字 (2).ext」另存。
func (s *Store) CommitUpload(id string, keep int, overwrite bool) (finalName string, archived bool, err error) {
	assembled, ref, err := s.AssembleUpload(id)
	if err != nil {
		return "", false, err
	}
	defer func() {
		if err != nil || ref == nil {
			return
		}
		if ref.IsScan() && ref.Share != nil {
			s.noteCatalogScan(ref.Share.ID)
			return
		}
		if ref.Project != nil {
			s.noteCatalogProject(ref.Project.ID)
		}
	}()
	unlock := s.lockDest(ref.Path)
	defer unlock()
	dir := filepath.Dir(ref.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}
	if st, err := os.Stat(ref.Path); err == nil && st.IsDir() {
		return "", false, fmt.Errorf("已有同名文件夹「%s」", ref.Name)
	}

	finalName = ref.Name
	scanReplace := false
	if fileExists(ref.Path) {
		if overwrite {
			switch planOverwrite(assembled, ref.Path) {
			case overwriteSkip:
				return s.finishUpload(id, ref.Name, false)
			case overwriteArchive:
				if ref.IsScan() {
					scanReplace = true // 扫描共享没有旁路版本：下面先存档旧文件再原子替换
				} else if archived, err = s.overwritePrepare(ref, keep); err != nil {
					return "", false, err
				}
			default:
				if err := removeIfExists(ref.Path); err != nil {
					return "", false, err
				}
			}
		} else {
			finalName = UniqueName(ref.Name, func(n string) bool {
				return fileExists(filepath.Join(dir, n))
			})
		}
	}
	dest := filepath.Join(dir, finalName)
	if ref.IsScan() && scanReplace {
		if archived, err = s.replaceScanFile(assembled, ref, keep); err != nil {
			return "", archived, err
		}
	} else if ref.IsScan() {
		if err := copyAssembledTo(assembled, dest); err != nil {
			return "", archived, err
		}
		ref.Path = dest
		if finalName != ref.Name {
			ref.ScanRel = joinRelName(parentScanRel(ref.ScanRel), finalName)
			ref.Name = finalName
		}
	} else if err := os.Rename(assembled, dest); err != nil {
		return "", archived, err
	}
	return s.finishUpload(id, finalName, archived)
}

// RejectUpload 扫描没过：把合并结果留在隔离区的「已拦截」目录，块清掉。
// 留着是为了管理员能取证，也便于误报时手工放行。
func (s *Store) RejectUpload(id, reason string) error {
	m, err := s.readUploadMeta(id)
	if err != nil {
		return err
	}
	dst := s.SysPath(QuarantDir, "已拦截", time.Now().Format("20060102-150405")+"_"+m.Name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	src := filepath.Join(s.uploadDir(id), "assembled")
	if fileExists(src) {
		if err := os.Rename(src, dst); err != nil {
			return err
		}
		note := fmt.Sprintf("时间: %s\n设备: %s\n落点: %s/%s\n原因: %s\n",
			now(), m.DeviceID, m.ProjectID, m.Category, reason)
		_ = os.WriteFile(dst+".txt", []byte(note), 0o600)
	}
	s.discardUpload(id)
	return nil
}

// HasActiveUploads 隔离区里是否还有未完成的上传会话（自动更新前判断用）。
func (s *Store) HasActiveUploads() bool { return s.hasActiveUploads("", "") }

// hasActiveUploads 是否有未完成的上传会话。shareID / projectID 空则不按该项过滤。
// 调用方须已持写锁或能接受与并发上传的竞态（改名路径持写锁）。
func (s *Store) hasActiveUploads(shareID, projectID string) bool {
	entries, err := os.ReadDir(s.SysPath(QuarantDir))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "已拦截" {
			continue
		}
		m, err := s.readUploadMeta(e.Name())
		if err != nil {
			continue
		}
		if shareID != "" && m.ShareID != shareID {
			continue
		}
		if projectID != "" && m.ProjectID != projectID {
			continue
		}
		return true
	}
	return false
}

// PurgeUploads 清理超过 hours 小时没动静的未完成会话。
func (s *Store) PurgeUploads(hours int) int {
	if hours <= 0 {
		hours = 48
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour)
	entries, err := os.ReadDir(s.SysPath(QuarantDir))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "已拦截" {
			continue
		}
		fi, err := e.Info()
		if err != nil || fi.ModTime().After(cutoff) {
			continue
		}
		if os.RemoveAll(s.SysPath(QuarantDir, e.Name())) == nil {
			s.deleteUploadMeta(e.Name())
			n++
		}
	}
	return n
}
