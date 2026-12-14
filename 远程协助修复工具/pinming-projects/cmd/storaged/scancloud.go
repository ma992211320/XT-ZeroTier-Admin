package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"pinming-projects/internal/cloudio"
	"sort"
	"sync"
	"time"

	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

type scanCloudFile struct {
	Path    string
	Change  string `json:",omitempty"`
	Size    int64
	MTimeNS int64
	Dir     bool
	FileID  int64 `json:",omitempty"`
}
type scanCloudManifest struct {
	Snapshot string
	Binding  string
	Entries  []scanCloudFile
}
type ScanCloudProgress struct {
	State    string    `json:"state"`
	Count    int       `json:"count"`
	Ready    int       `json:"ready"`
	Updated  time.Time `json:"updated"`
	Detail   string    `json:"detail,omitempty"`
	Snapshot string    `json:"snapshot,omitempty"`
}

var (
	// 扫描镜像首次同步：文件按路径顺序派发给这么多线程同时上传，每个线程最多持有一份 scanBufferMax 的内存。
	scanUploadWorkers = 4
	// 文件记录攒批提交给网站，每批上限（网站单批最多收 500 条）。
	scanEntryBatch = 500
	// 不超过这个大小的文件一次读进内存，算完哈希直接从内存上传；更大的文件流式上传。
	scanBufferMax int64 = 16 << 20
	// 变更戳上的时间按系统时钟的节拍走（Linux 最长 10 毫秒，Windows 15.6 毫秒）。这么久之内写过的文件，
	// 戳分辨不出同一个节拍里的再次写入，上传时不能只靠它，退回流式（读两遍比哈希）。
	scanStampSettle = 25 * time.Millisecond

	errScanSourceChanged = errors.New("文件在同步过程中变化")
)

// scanStamp 文件变更戳：能认出同长度、同修改时间的替换（每次写入都会更新它，复制工具也改不了）。
type scanStamp struct {
	ID string
	At time.Time
}

// Use a filesystem-independent key for local state; the server's share ID is opaque.
func scanCloudFilePath(root, share, which string) string {
	key := sha256.Sum256([]byte(share))
	return filepath.Join(root, store.SysDir, "cloud", "scan", fmt.Sprintf("%x.%s.json", key, which))
}
func writeScanJSON(dest string, v any) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dest), "scan-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(v)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), dest)
}
func readScanJSON(src string, v any) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(f).Decode(v)
}
func walkScanCloud(ctx context.Context, st *store.Store, share string, root *os.Root, visit func(scanCloudFile) error, progress func(int)) (string, error) {
	count := 0
	dirs := []string{""}
	var binding string
	lastUpdate := time.Now()
	for len(dirs) > 0 {
		dir := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		b, err := st.VisitScanSyncMetadata(ctx, share, dir, binding, func(r store.ScanSyncEntry) error {
			if err := cloudio.Yield(ctx); err != nil {
				return err
			}
			if count%32 == 0 {
				if err := cloudio.Wait(ctx, 0); err != nil {
					return err
				}
			}
			file := scanCloudFile{Path: r.Path, Size: r.Size, MTimeNS: r.ModTime.UnixNano(), Dir: r.IsDir}
			if !file.Dir {
				change, err := scanFileChange(ctx, root, file)
				if err != nil {
					return err
				}
				file.Change = change
			}
			if err := visit(file); err != nil {
				return err
			}
			count++
			if time.Since(lastUpdate) >= 3*time.Second {
				progress(count)
				lastUpdate = time.Now()
			}
			if r.IsDir {
				dirs = append(dirs, r.Path)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		binding = b
	}
	return binding, nil
}
func scanCloudList(ctx context.Context, st *store.Store, share string, root *os.Root, progress func(int)) ([]scanCloudFile, string, error) {
	var files []scanCloudFile
	binding, err := walkScanCloud(ctx, st, share, root, func(f scanCloudFile) error {
		files = append(files, f)
		return nil
	}, progress)
	if err != nil {
		return nil, "", err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, binding, nil
}

// Compare the final walk against the original sorted entries. The bitmap also
// rejects duplicates if directory entries are changing during enumeration.
func verifyScanCloudList(ctx context.Context, st *store.Store, share string, root *os.Root, files []scanCloudFile, binding string, progress func(int)) error {
	seen := make([]uint64, (len(files)+63)/64)
	count := 0
	changed := errors.New("目录在同步过程中变化，将重试")
	end, err := walkScanCloud(ctx, st, share, root, func(f scanCloudFile) error {
		i := sort.Search(len(files), func(i int) bool { return files[i].Path >= f.Path })
		if i == len(files) || !sameScanFile(files[i], f) {
			return changed
		}
		bit := uint64(1) << uint(i%64)
		if seen[i/64]&bit != 0 {
			return changed
		}
		seen[i/64] |= bit
		count++
		return nil
	}, progress)
	if err != nil {
		return err
	}
	if count != len(files) || end != binding {
		return changed
	}
	return nil
}
func sameScanFile(a, b scanCloudFile) bool {
	return a.Path == b.Path && a.Dir == b.Dir && a.Size == b.Size && a.MTimeNS == b.MTimeNS && a.Change == b.Change
}
func scanCloudErr(err error) string {
	var e *pmcloud.Error
	if errors.As(err, &e) {
		return e.Error()
	}
	if errors.Is(err, context.Canceled) {
		return "同步已停止"
	}
	// Network library errors can contain presigned URLs. Do not persist them in status.
	if errors.Is(err, store.ErrScanPath) || errors.Is(err, os.ErrPermission) {
		return "储存端服务无法读取扫描目录，请检查目录和服务账号的读取权限"
	}
	if errors.Is(err, store.ErrScanTooMany) {
		return store.ErrScanTooMany.Error()
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return "本地文件或目录暂不可读，请检查磁盘和访问权限"
	}
	return "未完成同步，将自动重试。请检查网络、文件改动和共享目录。"
}

// The scan worker runs independently of ACL polling, firewall updates and library maintenance.
// One goroutine owns its state and completes (or cancels) each pass before scheduling the next.
func (rt *Runtime) scanCloudLoop() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-rt.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	timer := time.NewTimer(0)
	defer timer.Stop()
	defer rt.scanCloud.closeWatches()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			rt.runScanCloud(ctx)
			timer.Reset(time.Minute)
		}
	}
}

// Enabled markers are written by the UI when the share is opted in. These can
// identify shares for a local error report; only the server may authorize an upload.
func (rt *Runtime) scanCloudBlocked(detail string) {
	rt.scanCloud.controlUnavailable()
	for _, sh := range rt.st.ListShares() {
		if !sh.IsScan() {
			continue
		}
		if _, err := os.Stat(scanCloudFilePath(rt.st.Root(), sh.ID, "enabled")); err == nil {
			rt.saveScanProgress(sh.ID, "failed", 0, 0, detail)
		}
	}
}

func (rt *Runtime) runScanCloud(ctx context.Context) {
	w := &rt.scanCloud
	if rt.licensePaused.Load() {
		rt.scanCloudBlocked("储存端许可暂停，等待服务恢复授权")
		return
	}
	api, ok := rt.cloudAPI()
	if !ok {
		rt.scanCloudBlocked("储存端服务未能读取安装授权，请检查储存端授权状态")
		return
	}
	state, err := api.ScanRetain(ctx, "", nil)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		detail := "储存端服务未能从网站取得共享清单"
		var apiErr *pmcloud.Error
		if errors.As(err, &apiErr) {
			detail += "：" + apiErr.Error()
		}
		rt.scanCloudBlocked(detail)
		return
	}
	if !state.Enabled {
		w.controlUnavailable()
		for _, id := range state.Shares {
			rt.saveScanProgress(id, "failed", 0, 0, "网站当前未允许这台储存端上传扫描共享")
		}
		return
	}
	w.reconcile(state.Shares)
	for _, id := range state.Shares {
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		s := w.shares[id]
		if s == nil {
			s = loadScanSchedule(rt.st.Root(), id, now)
			w.shares[id] = s
		}
		w.pollWatch(rt.st, id, s, now)
		active := state.Active[id]
		if active != "" && s.detailsChecked != active {
			restoreScanDetails(rt.mirrorContext(ctx), rt.st.Root(), id, active)
			s.detailsChecked = active
		}
		if !s.due(active, now) {
			if s.restoreReady && s.failures == 0 && s.check.readyFor(active) {
				if err := writeScanJSON(scanCloudFilePath(rt.st.Root(), id, "status"), s.check.Progress); err == nil {
					s.restoreReady = false
				}
			}
			continue
		}
		// Events observed during the pass remain signalled on the Windows handle until the next poll.
		s.dirty = false
		w.published = ""
		err := rt.syncScanShare(ctx, api, id, active)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.recordFailure(active, time.Now())
			rt.saveScanProgress(id, "failed", 0, 0, scanCloudErr(err))
			log.Printf("扫描共享云端同步未完成（%s）：%s", id, scanCloudErr(err))
			continue
		}
		s.recordSuccess(rt.st.Root(), id, w.published, now, time.Now())
	}
}
func (rt *Runtime) saveScanProgress(id, state string, total, ready int, detail string) {
	rt.writeScanProgress(id, ScanCloudProgress{State: state, Count: total, Ready: ready, Detail: detail})
}
func (rt *Runtime) saveScanReady(id, snapshot string, count int) {
	rt.writeScanProgress(id, ScanCloudProgress{State: "ready", Snapshot: snapshot, Count: count, Ready: count})
}
func (rt *Runtime) writeScanProgress(id string, progress ScanCloudProgress) {
	progress.Updated = time.Now()
	if err := writeScanJSON(scanCloudFilePath(rt.st.Root(), id, "status"), progress); err != nil {
		log.Printf("无法保存扫描共享进度（%s）：%v", id, err)
	}
}
func (rt *Runtime) syncScanShare(ctx context.Context, api *pmcloud.Storage, id, active string) error {
	ctx = rt.mirrorContext(ctx)
	defer scanBackground()()
	phase := "scanning"
	if active != "" {
		phase = "checking"
	}
	rt.saveScanProgress(id, phase, 0, 0, "")
	rootPath, _, err := rt.st.ResolveScan(id, "")
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	files, binding, err := scanCloudList(ctx, rt.st, id, root, func(n int) {
		rt.saveScanProgress(id, phase, n, 0, "")
	})
	if err != nil {
		return err
	}
	// Verify the pinned root is the directory from which this authoritative listing was read.
	pinned, err := root.Stat(".")
	if err != nil {
		return err
	}
	verifyRoot := func() error {
		name, _, err := rt.st.ResolveScan(id, "")
		if err != nil {
			return err
		}
		current, err := os.Stat(name)
		if err != nil {
			return err
		}
		if name != rootPath || !os.SameFile(pinned, current) {
			return errors.New("共享目录已更换")
		}
		return nil
	}
	if err := verifyRoot(); err != nil {
		return err
	}
	local := scanCloudFilePath(rt.st.Root(), id, "manifest")
	// A commit may succeed on the website even when its HTTP response is lost.
	// A pending manifest is authoritative only if its snapshot matches the website.
	pending := scanCloudFilePath(rt.st.Root(), id, "pending")
	known, identical := matchScanManifest(ctx, pending, active, binding, files)
	if known {
		// Keep this confirmed generation before staging another. A later
		// failed commit must not overwrite the only cache for the active one.
		if err := os.Rename(pending, local); err != nil && !identical {
			return err
		}
	} else {
		known, identical = matchScanManifest(ctx, local, active, binding, files)
	}
	detailsRecorded := observeScanDetails(ctx, rt.st.Root(), id, active, known, identical, files)
	if identical {
		rt.scanCloud.published = active
		rt.saveScanReady(id, active, len(files))
		return nil
	}
	fileCount := 0
	for _, f := range files {
		if !f.Dir {
			fileCount++
		}
	}
	snap, previous, err := api.ScanBegin(ctx, id, binding, fileCount)
	if err != nil {
		return err
	}
	phase = "reusing"
	rt.saveScanProgress(id, phase, len(files), 0, "")
	// 目录记录先发：网站上父目录一定先于子项（首次同步中网页端按文件夹浏览、发布时校验父目录都靠这个），
	// 文件夹结构也一开始就完整可见。
	dirs := make([]pmcloud.ScanEntry, 0, scanEntryBatch)
	dirCount := 0
	for _, f := range files {
		if !f.Dir {
			continue
		}
		dirCount++
		dirs = append(dirs, pmcloud.ScanEntry{Path: f.Path, Dir: true, MTime: time.Unix(0, f.MTimeNS).Unix()})
		if len(dirs) == cap(dirs) {
			if err := api.ScanEntries(ctx, id, snap, dirs); err != nil {
				return err
			}
			dirs = dirs[:0]
		}
	}
	if len(dirs) > 0 {
		if err := api.ScanEntries(ctx, id, snap, dirs); err != nil {
			return err
		}
	}
	// 文件并行上传：按路径顺序派发给固定数量的线程，传完的记录攒批提交（同一时间只有一批在发）。
	// 任何一个失败就取消其余上传，这一轮作废、下一分钟重来；传完的网站留着，重来时不重传。
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex // 下面的共享状态只在这个锁里动
		batch    []pmcloud.ScanEntry
		failed   error
		done     int
		lastSave = time.Now()
	)
	sem := make(chan struct{}, scanUploadWorkers)
	add := func(e pmcloud.ScanEntry) error { // 调用方持 mu
		batch = append(batch, e)
		done++
		if len(batch) < scanEntryBatch {
			return nil
		}
		if err := api.ScanEntries(ctx, id, snap, batch); err != nil {
			return err
		}
		batch = batch[:0]
		return nil
	}
	entry := func(e pmcloud.ScanEntry, err error) { // 调用方持 mu：记一条；出错就取消其余上传
		if err == nil {
			err = add(e)
		}
		if err == nil {
			if time.Since(lastSave) > 3*time.Second {
				lastSave = time.Now()
				rt.saveScanProgress(id, phase, len(files), dirCount+done, "")
			}
			return
		}
		if failed == nil && !errors.Is(err, context.Canceled) {
			failed = err
		}
		cancel()
	}
	mtimeOf := func(f *scanCloudFile) int64 { return time.Unix(0, f.MTimeNS).Unix() }
	todo := make([]*scanCloudFile, 0, len(files))
	for i := range files {
		f := &files[i]
		if f.Dir {
			continue
		}
		if f.FileID > 0 {
			// 上一版就有、没变的文件直接沿用，不用传
			mu.Lock()
			entry(pmcloud.ScanEntry{Path: f.Path, FileID: f.FileID, MTime: mtimeOf(f)}, nil)
			mu.Unlock()
			continue
		}
		todo = append(todo, f)
	}
	// 批量核对：上一轮没跑完时，网站上留着那一轮的记录（previous）。已经登记过、大小和修改时间都没变的文件直接沿用
	// 当时的 file_id，不打开文件、不算校验值；其余的才逐个处理。网站不支持这一步（老网站）或出错，就当全部没命中。
	if previous != "" {
		kept := make([]*scanCloudFile, 0, len(todo))
		start := 0
		for start < len(todo) && failed == nil && ctx.Err() == nil {
			end := min(start+scanEntryBatch, len(todo))
			items := make([]pmcloud.ScanReuseItem, 0, end-start)
			for _, f := range todo[start:end] {
				items = append(items, pmcloud.ScanReuseItem{Path: f.Path, Size: f.Size, MTime: mtimeOf(f)})
			}
			ids, err := api.ScanReuse(ctx, id, snap, previous, items)
			if err != nil {
				if ctx.Err() != nil || pmcloud.IsCode(err, "SCAN_CHANGED") {
					return err
				}
				log.Printf("扫描共享批量核对未完成（%s）：%s，这一轮按原来的办法逐个处理", id, scanCloudErr(err))
				break
			}
			for i, fileID := range ids {
				f := todo[start+i]
				if fileID < 1 {
					kept = append(kept, f)
					continue
				}
				f.FileID = fileID // 记进本地清单，下一轮没变的话直接沿用
				mu.Lock()
				entry(pmcloud.ScanEntry{Path: f.Path, FileID: fileID, MTime: mtimeOf(f)}, nil)
				mu.Unlock()
			}
			start = end
		}
		todo = append(kept, todo[start:]...)
		if failed != nil {
			return failed
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if len(todo) > 0 {
		phase = "syncing"
		rt.saveScanProgress(id, phase, len(files), dirCount+done, "")
	}
	for _, item := range todo {
		if runCtx.Err() != nil {
			break
		}
		f := item
		select {
		case sem <- struct{}{}:
		case <-runCtx.Done():
		}
		if runCtx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer scanBackground()()
			defer func() { <-sem }()
			fileID, err := uploadScanFile(runCtx, api, root, id, snap, *f)
			mu.Lock()
			defer mu.Unlock()
			f.FileID = fileID // 记进本地清单，下一轮没变的话直接沿用
			entry(pmcloud.ScanEntry{Path: f.Path, FileID: fileID, MTime: mtimeOf(f)}, err)
		}()
	}
	wg.Wait()
	if failed != nil {
		return failed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(batch) > 0 {
		if err := api.ScanEntries(ctx, id, snap, batch); err != nil {
			return err
		}
	}
	rt.saveScanProgress(id, "verifying", len(files), 0, "")
	err = verifyScanCloudList(ctx, rt.st, id, root, files, binding, func(n int) {
		rt.saveScanProgress(id, "verifying", len(files), n, "")
	})
	if err != nil {
		return err
	}
	if err := verifyRoot(); err != nil {
		return err
	}
	rt.saveScanProgress(id, "publishing", len(files), len(files), "")
	if err := writeScanManifest(pending, snap, binding, files); err != nil {
		return err
	}
	if detailsRecorded {
		stageScanDetails(ctx, rt.st.Root(), id, snap)
	}
	if err := api.ScanCommit(ctx, id, snap, len(files)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A disconnected response can follow a committed transaction. Never
		// announce completion from the local pending manifest alone.
		confirmed, checkErr := api.ScanRetain(ctx, "", nil)
		if checkErr != nil || !confirmed.Enabled || confirmed.Active[id] != snap {
			return err
		}
	}
	rt.scanCloud.published = snap
	if err := os.Rename(pending, local); err != nil {
		// The acknowledged manifest remains recoverable under its pending name.
		log.Printf("扫描共享已发布，稍后将按已确认的版本读取本地清单")
	}
	rt.saveScanReady(id, snap, len(files))
	return nil
}

func uploadScanFile(ctx context.Context, api *pmcloud.Storage, root *os.Root, share, snap string, meta scanCloudFile) (int64, error) {
	f, err := root.Open(filepath.FromSlash(meta.Path))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	listed := func() error { // 源文件还是清单里那一份：普通文件、长度和修改时间都没变
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Size() != meta.Size || st.ModTime().UnixNano() != meta.MTimeNS {
			return errScanSourceChanged
		}
		return nil
	}
	if err := listed(); err != nil {
		return 0, err
	}
	if meta.Size <= scanBufferMax {
		return scanBufferUpload(ctx, api, f, listed, share, snap, meta)
	}
	return scanStreamUpload(ctx, api, f, listed, share, snap, meta)
}

// scanPutFile 按校验值向网站登记（网站已有同样内容时直接给出现成的文件），上传后复核源文件再合并。
func scanPutFile(ctx context.Context, api *pmcloud.Storage, share, snap string, meta scanCloudFile, sha string, put func(pmcloud.UploadPlan) error, settled func() error) (int64, error) {
	dir, name := path.Split(meta.Path)
	if len(dir) > 0 {
		dir = dir[:len(dir)-1]
	}
	op := pmcloud.NewOpID()
	for attempt := 0; attempt < 3; attempt++ {
		plan, err := api.ScanInit(ctx, share, snap, op, dir, name, meta.Size, sha)
		if pmcloud.IsCode(err, "UPLOAD_EXPIRED") {
			op = pmcloud.NewOpID()
			continue
		}
		if err != nil {
			return 0, err
		}
		if !plan.Done {
			if err = put(plan); errors.Is(err, pmcloud.ErrURLExpired) {
				continue
			}
			if err != nil {
				return 0, err
			}
			if err = settled(); err != nil {
				return 0, err
			}
			if err = api.ScanComplete(ctx, share, snap, plan.FileID); pmcloud.IsCode(err, "UPLOAD_EXPIRED") {
				op = pmcloud.NewOpID()
				continue
			}
			if err != nil {
				return 0, err
			}
		}
		return plan.FileID, nil
	}
	return 0, errors.New("分片需要重新签发，下一轮重试")
}

// 小文件一次读进内存：哈希和上传用同一份数据，磁盘只读一遍。读之前记下变更戳，传完再比一次，
// 同长度、同修改时间的替换也能发现。刚写过的文件戳不可靠（见 scanStampSettle），走流式。
func scanBufferUpload(ctx context.Context, api *pmcloud.Storage, f *os.File, listed func() error, share, snap string, meta scanCloudFile) (int64, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	stamp, ok := fastScanFileStamp(f, st)
	if !ok || time.Since(stamp.At) < scanStampSettle {
		return scanStreamUpload(ctx, api, f, listed, share, snap, meta)
	}
	data := make([]byte, meta.Size)
	if _, err := io.ReadFull(cloudio.Reader(ctx, io.NewSectionReader(f, 0, meta.Size)), data); err != nil {
		return 0, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if err := listed(); err != nil {
		return 0, err
	}
	settled := func() error {
		if err := listed(); err != nil {
			return err
		}
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if again, ok := fastScanFileStamp(f, st); !ok || again.ID != stamp.ID {
			return errScanSourceChanged
		}
		return nil
	}
	return scanPutFile(ctx, api, share, snap, meta, sha, func(p pmcloud.UploadPlan) error {
		return pmcloud.PutScanBuffer(ctx, data, sha, p)
	}, settled)
}

// 大文件流式上传：先整读一遍算哈希，再从头读着传，传完的校验值必须一致。
func scanStreamUpload(ctx context.Context, api *pmcloud.Storage, f *os.File, listed func() error, share, snap string, meta scanCloudFile) (int64, error) {
	sha, err := scanFileDigest(ctx, f)
	if err != nil {
		return 0, err
	}
	if err := listed(); err != nil {
		return 0, err
	}
	return scanPutFile(ctx, api, share, snap, meta, sha, func(p pmcloud.UploadPlan) error {
		return pmcloud.PutScanParts(ctx, f, meta.Size, sha, p)
	}, listed)
}

// Prefer the filesystem change stamp over mtime alone. Some copy tools preserve
// mtime and length when replacing a file. Filesystems without a change stamp
// fall back to a streaming hash so the published revision still follows content.
func scanFileChange(ctx context.Context, root *os.Root, meta scanCloudFile) (string, error) {
	f, err := root.Open(filepath.FromSlash(meta.Path))
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() != meta.Size || st.ModTime().UnixNano() != meta.MTimeNS {
		return "", errors.New("扫描期间源文件已变化")
	}
	if stamp, ok := fastScanFileStamp(f, st); ok {
		return stamp.ID, nil
	}
	return scanFileDigest(ctx, f)
}
func scanFileDigest(ctx context.Context, f *os.File) (string, error) {
	h := sha256.New()
	buf := make([]byte, 128<<10)
	reader := cloudio.Reader(ctx, f)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := reader.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
