package pmclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// 传输队列：界面把任务丢进来就不用管了，队列最多 5 路并行并持续回报进度。
//
// 小文件并发能少等握手；大文件会在同一条 ZeroTier 链路上抢带宽，属预期。
// 上传、下载、打包共用这 5 个名额。正在传一个文件夹时，再点别的夹会立刻入队，
// 有空闲工人就马上开传。

const QueueWorkers = 5

var ErrQueueClosed = errors.New("储存端已断开")

// Task 队列里的一项。
type Task struct {
	ID            string
	Kind          string // upload / download / zip
	Name          string
	LocalPath     string // 上传：源文件；下载：目标目录
	Target        UploadTarget
	FileID        string
	VersionID     string // 下载历史版本时走 /api/versions/download
	DrivePath     string // 个人网盘路径
	ProjectID     string
	ShareID       string
	Category      string
	ZipPath       string   // 项目分类内子路径；"." 表示分类根
	FileIDs       []string // 勾选的文件或文件夹；空则按目录打包
	OpenAfter     bool     // 下载完成后用系统默认程序打开（在线查看）
	Server        string   // 所属储存端（ServerKey）。切到别的储存端时暂停，切回来自动继续
	CloudOp       string   // 非空：这个上传走云端（储存端连不上），重试复用同一个操作 ID
	CloudPick     bool     // 用户在云端页主动选的上传（储存端在线时计流量）；false 是连不上储存端自动转云端
	CloudFile     int64    // clouddl：要从云端下载的文件
	CloudSnapshot string
	CloudSHA      string // clouddl：内容校验，下载完核对
	Size          int64  // clouddl：文件大小
}

// CloudHook 储存端连不上时把上传转到云端、从云端下载。界面层实现（要账号令牌和网站地址）。
type CloudHook interface {
	// Usable 这台储存端开通了云端，本机账号也登录着。
	Usable() bool
	// StorageDown 已确认连不上储存端，新的上传直接走云端。
	StorageDown() bool
	// Upload 把 t.LocalPath 传到云端 t.Target，进度照常报给 onProgress。
	Upload(ctx context.Context, t Task, onProgress ProgressFunc) error
	// Download 把云端文件 t.CloudFile 下载到 t.LocalPath 目录。
	Download(ctx context.Context, t Task, onProgress ProgressFunc) error
}

// Queue 传输队列。
type Queue struct {
	cli     *Client
	ctx     context.Context
	stop    context.CancelFunc
	slots   chan struct{}
	workers sync.WaitGroup

	mu      sync.Mutex
	items   map[string]*Progress
	order   []string
	tasks   map[string]Task
	pausing map[string]bool
	// switching 用户同意「改传云端」的正在直传的任务：这次取消后不算取消，接着用同一个任务传云端
	switching map[string]bool
	held      map[string]bool // 因切换储存端而暂停的任务，切回来自动继续
	resuming  map[string]bool // 等前一次暂停的执行结束后，再重新入队
	journal   func([]PendingUpload)
	journalMu sync.Mutex
	cancels   map[string]context.CancelFunc
	cloud     CloudHook

	ready  []string
	queued map[string]bool
	wake   chan struct{}
	notify ProgressFunc
	once   sync.Once
	opener func(string) error
}

// NewQueue 建队列。notify 会在每次进度变化时被调用（界面用它推事件）。
func NewQueue(cli *Client, notify ProgressFunc) *Queue {
	return NewScopedQueue(context.Background(), cli, notify, nil)
}

// NewScopedQueue 将队列绑定到一台储存端。多个队列可共用有缓冲的 slots 限制总并发量。
func NewScopedQueue(parent context.Context, cli *Client, notify ProgressFunc, slots chan struct{}) *Queue {
	ctx, stop := context.WithCancel(parent)
	return &Queue{
		cli: cli, notify: notify, ctx: ctx, stop: stop, slots: slots,
		items:     map[string]*Progress{},
		tasks:     map[string]Task{},
		pausing:   map[string]bool{},
		switching: map[string]bool{},
		held:      map[string]bool{},
		resuming:  map[string]bool{},
		cancels:   map[string]context.CancelFunc{},
		queued:    map[string]bool{},
		wake:      make(chan struct{}, 1),
	}
}

// Start 起工作协程（幂等）。
func (q *Queue) Start() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ctx.Err() != nil {
		return
	}
	q.once.Do(func() {
		q.workers.Add(QueueWorkers)
		for i := 0; i < QueueWorkers; i++ {
			go q.loop()
		}
	})
}

// Stop 断开时暂停未完成的任务，等待工作协程退出，并返回供下次连接恢复的记录。
func (q *Queue) Stop() []PendingUpload {
	q.mu.Lock()
	q.stop()
	for id, p := range q.items {
		if p.State == "waiting" || p.State == "running" {
			if _, tracked := q.tasks[id]; !tracked {
				p.State, p.Message = "canceled", "储存端已断开"
				continue
			}
			p.State, p.Message = "paused", "储存端已断开，重新连接后继续"
			q.held[id] = true
		}
	}
	cancels := make([]context.CancelFunc, 0, len(q.cancels))
	for _, cancel := range q.cancels {
		cancels = append(cancels, cancel)
	}
	q.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	q.workers.Wait()
	return q.Pending()
}

// Add 入队。返回任务 ID，储存端已断开时返回空字符串。
func (q *Queue) Add(t Task) string {
	if t.ID == "" {
		t.ID = "t" + newCloudOp()
	}
	if t.Server == "" {
		t.Server = q.serverKey()
	}
	p := Progress{ID: t.ID, Name: t.Name, Kind: TransferKind(t.Kind), State: "waiting", LocalPath: t.LocalPath, DrivePath: t.DrivePath}
	if !q.record(t, p) {
		return ""
	}
	q.writeJournal()
	q.enqueue(t.ID)
	return t.ID
}

func TransferKind(kind string) string {
	switch kind {
	case "driveup":
		return "upload"
	case "drivedl", "clouddl", "scancloudzip":
		return "download"
	default:
		return kind
	}
}

func (q *Queue) record(t Task, p Progress) bool {
	q.mu.Lock()
	if q.ctx.Err() != nil || q.items[t.ID] != nil {
		q.mu.Unlock()
		return false
	}
	if p.State == "paused" {
		q.pausing[t.ID] = true
	}
	q.tasks[t.ID] = t
	q.order = append(q.order, t.ID)
	p.Server = t.Server
	applyTarget(&p, t.Target)
	q.items[t.ID] = &p
	snapshot := p
	q.mu.Unlock()
	q.emit(snapshot)
	return true
}

func (q *Queue) enqueue(id string) {
	q.mu.Lock()
	p := q.items[id]
	if q.ctx.Err() != nil || p == nil || p.State != "waiting" || q.queued[id] || q.cancels[id] != nil {
		q.mu.Unlock()
		return
	}
	q.queued[id] = true
	q.ready = append(q.ready, id)
	q.mu.Unlock()
	q.Start()
	q.signal()
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// AddUploads 批量加上传任务，文件夹按相对路径展开，先建祖先目录再入队。
// 只选到空文件夹时建夹、不入队文件，返回空切片。
func (q *Queue) AddUploads(paths []string, tgt UploadTarget) ([]string, error) {
	return q.AddUploadsWith(paths, tgt, nil)
}

// AddUploadsWith 同 AddUploads，decide 可逐个改落地名和覆盖方式，返回 false 跳过该文件。
func (q *Queue) AddUploadsWith(paths []string, tgt UploadTarget, decide func(f UploadItem, t *UploadTarget) bool) ([]string, error) {
	if q.ctx.Err() != nil {
		return nil, ErrQueueClosed
	}
	files, dirs, err := expandUploads(paths)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 && len(dirs) == 0 {
		return nil, fmt.Errorf("没有找到可上传的文件")
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.Count(dirs[i], "/") < strings.Count(dirs[j], "/")
	})
	for _, d := range dirs {
		if err := q.ensureUploadRel(tgt, d); err != nil {
			return nil, err
		}
	}
	ids := make([]string, 0, len(files))
	for _, f := range files {
		ft := tgt
		if tgt.ProjectID == "" {
			ft.ScanPath = joinRel(tgt.ScanPath, f.RelDir)
			ft.RelDir = ""
		} else {
			ft.RelDir = joinRel(tgt.RelDir, f.RelDir)
		}
		if decide != nil && !decide(f, &ft) {
			continue
		}
		name := filepath.Base(f.Path)
		if ft.Name != "" {
			name = ft.Name
		}
		id := q.Add(Task{
			Kind: "upload", Name: name, LocalPath: f.Path, Target: ft,
		})
		if id == "" {
			return ids, ErrQueueClosed
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (q *Queue) ensureUploadRel(tgt UploadTarget, extra string) error {
	if q.ctx.Err() != nil {
		return ErrQueueClosed
	}
	if q.cli == nil {
		return nil
	}
	if tgt.ProjectID == "" {
		return q.cli.ensureScanPath(q.ctx, tgt.ShareID, joinRel(tgt.ScanPath, extra))
	}
	return q.cli.ensureCatPath(q.ctx, tgt.ProjectID, tgt.Category, joinRel(tgt.RelDir, extra))
}

// List 当前队列快照，最近加入的排在前面。
func (q *Queue) List() []Progress {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Progress, 0, len(q.order))
	for i := len(q.order) - 1; i >= 0; i-- {
		if p := q.items[q.order[i]]; p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// Cancel 取消一个还在跑、排队或已暂停的任务。取消后不再自动续传。
func (q *Queue) Cancel(id string) {
	q.mu.Lock()
	if q.ctx.Err() != nil {
		q.mu.Unlock()
		return
	}
	delete(q.pausing, id)
	delete(q.resuming, id)
	delete(q.switching, id)
	cancel := q.cancels[id]
	p := q.items[id]
	if p != nil && (p.State == "waiting" || p.State == "running" || p.State == "paused") {
		p.State = "canceled"
		p.Message = "已取消"
	}
	var cp Progress
	if p != nil {
		cp = *p
	}
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if p != nil {
		q.emit(cp)
		q.writeJournal()
	}
}

// Pause 暂停传输中或排队中的任务，已传到储存端的块保留。
func (q *Queue) Pause(id string) {
	q.mu.Lock()
	p := q.items[id]
	if q.ctx.Err() != nil || p == nil || (p.State != "waiting" && p.State != "running") {
		q.mu.Unlock()
		return
	}
	if q.pausing == nil {
		q.pausing = map[string]bool{}
	}
	q.pausing[id] = true
	p.State = "paused"
	p.Message = "已暂停"
	cp := *p
	cancel := q.cancels[id]
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	q.emit(cp)
	q.writeJournal()
}

// Resume 把已暂停的任务重新放进队列。
func (q *Queue) Resume(id string) {
	q.mu.Lock()
	p := q.items[id]
	t, ok := q.tasks[id]
	if q.ctx.Err() != nil || !ok || p == nil || p.State != "paused" {
		q.mu.Unlock()
		return
	}
	if q.cancels[id] != nil {
		q.resuming[id] = true
		q.mu.Unlock()
		return
	}
	delete(q.pausing, id)
	delete(q.held, id)
	if t.Kind == "upload" && !uploadSourceExists(t.LocalPath) {
		p.State = "failed"
		p.Message = "本机文件已不在"
		cp := *p
		q.mu.Unlock()
		q.emit(cp)
		q.writeJournal()
		return
	}
	p.State = "waiting"
	p.Message = ""
	cp := *p
	q.mu.Unlock()
	q.emit(cp)
	q.writeJournal()
	q.enqueue(id)
}

func uploadSourceExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (q *Queue) serverKey() string {
	if q.cli == nil {
		return ""
	}
	return q.cli.ServerKey()
}

// holdIfOtherServer 任务属于别的储存端：暂停并注明，切回去再继续。
func (q *Queue) holdIfOtherServer(t Task) bool {
	cur := q.serverKey()
	if t.Server == "" || t.Server == cur {
		return false
	}
	name := t.Server
	if q.cli != nil {
		name = q.cli.ServerName(t.Server)
	}
	q.mu.Lock()
	p := q.items[t.ID]
	if q.ctx.Err() != nil || p == nil || (p.State != "waiting" && p.State != "running") {
		q.mu.Unlock()
		return true
	}
	q.pausing[t.ID] = true
	q.held[t.ID] = true
	p.State = "paused"
	p.Message = "属于「" + name + "」，切回后自动继续"
	cp := *p
	cancel := q.cancels[t.ID]
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	q.emit(cp)
	q.writeJournal()
	return true
}

// ServerChanged 切换储存端后调用：别家的任务暂停，回到这台的任务自动继续。
func (q *Queue) ServerChanged() {
	cur := q.serverKey()
	q.mu.Lock()
	var hold, resume []Task
	for id, t := range q.tasks {
		p := q.items[id]
		if p == nil || t.Server == "" {
			continue
		}
		switch {
		case t.Server != cur && (p.State == "waiting" || p.State == "running"):
			hold = append(hold, t)
		case t.Server == cur && q.held[id] && p.State == "paused":
			resume = append(resume, t)
		}
	}
	q.mu.Unlock()
	for _, t := range hold {
		q.holdIfOtherServer(t)
	}
	for _, t := range resume {
		q.mu.Lock()
		delete(q.held, t.ID)
		q.mu.Unlock()
		q.Resume(t.ID)
	}
}

// SetCloud 设置云端兜底。不设则储存端连不上时上传照旧失败。
func (q *Queue) SetCloud(h CloudHook) {
	q.mu.Lock()
	q.cloud = h
	q.mu.Unlock()
}

func (q *Queue) cloudHook() CloudHook {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.cloud
}

func cloudUsable(ctx context.Context, hook CloudHook) bool {
	if scoped, ok := hook.(interface{ UsableContext(context.Context) bool }); ok {
		return scoped.UsableContext(ctx)
	}
	return hook.Usable()
}

// runUpload 能直连就直传储存端；已确认连不上、或直传中途断开时转到云端。
// 转云端是从头传，已传到储存端的块留在储存端隔离区，过期自动清理。扫描共享不走云端。
func (q *Queue) runUpload(ctx context.Context, t Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.mu.Lock()
	if cur, ok := q.tasks[t.ID]; ok {
		t = cur // 通道里的副本可能还没带上 CloudOp
	}
	q.mu.Unlock()
	hook := q.cloudHook()
	canCloud := hook != nil && t.Target.ProjectID != "" && t.Target.ShareID != ""
	if t.CloudOp == "" && canCloud && hook.StorageDown() && cloudUsable(ctx, hook) {
		var err error
		if t, err = q.markCloud(ctx, t.ID); err != nil {
			return err
		}
	}
	if t.CloudOp != "" {
		if hook == nil {
			return errors.New("云端不可用，请登录账号后重试")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return hook.Upload(ctx, t, q.set)
	}
	// 直传失败先别报给界面：要转云端的话，用户不该先看到一条「连不上储存端」
	var held *Progress
	report := q.set
	if canCloud {
		report = func(p Progress) {
			if p.State == "failed" {
				cp := p
				held = &cp
				return
			}
			q.set(p)
		}
	}
	err := q.cli.UploadFile(ctx, t.LocalPath, t.Target, t.ID, report)
	if err != nil && ctx.Err() == nil && canCloud && IsUnreachable(err) && cloudUsable(ctx, hook) {
		if t, err = q.markCloud(ctx, t.ID); err != nil {
			return err
		}
		q.set(Progress{ID: t.ID, Name: t.Name, Kind: "upload", State: "running", Message: "储存端连不上，改传云端…", Cloud: true})
		if err := ctx.Err(); err != nil {
			return err
		}
		return hook.Upload(ctx, t, q.set)
	}
	if held != nil {
		q.set(*held)
	}
	return err
}

// SwitchToCloud 用户在「上传慢」提示里点了同意：把还没传完的直传改成传云端。
// 同一个任务接着走（传输队列里不会先出现一条失败或取消），储存端在线时按主动上传计流量。
func (q *Queue) SwitchToCloud(id string) error {
	q.mu.Lock()
	if q.ctx.Err() != nil {
		q.mu.Unlock()
		return ErrQueueClosed
	}
	t, ok := q.tasks[id]
	p := q.items[id]
	if !ok || p == nil || t.Kind != "upload" {
		q.mu.Unlock()
		return errors.New("找不到这个上传任务")
	}
	if t.Target.ShareID == "" || t.Target.ProjectID == "" {
		q.mu.Unlock()
		return errors.New("只有项目里的文件能改传云端")
	}
	if p.State == "done" {
		q.mu.Unlock()
		return errors.New("已经传完了")
	}
	if t.CloudOp != "" {
		q.mu.Unlock()
		return nil
	}
	t.CloudOp, t.CloudPick = newCloudOp(), true
	q.tasks[id] = t
	state := p.State
	cancel := q.cancels[id]
	// 有 cancel 就是正在执行（可能还没报 running）：打断它，收尾时重新排队
	if cancel != nil {
		if q.switching == nil {
			q.switching = map[string]bool{}
		}
		q.switching[id] = true
	}
	q.mu.Unlock()
	q.writeJournal()
	switch {
	case cancel != nil:
		cancel() // 工作协程收尾时重新排队
	case state == "paused":
		q.Resume(id)
	case state == "failed" || state == "canceled":
		q.mu.Lock()
		p = q.items[id]
		if q.ctx.Err() != nil || p == nil || (p.State != "failed" && p.State != "canceled") {
			q.mu.Unlock()
			return ErrQueueClosed
		}
		p.State, p.Message, p.Cloud = "waiting", "改传云端…", true
		cp := *p
		q.mu.Unlock()
		q.emit(cp)
		q.writeJournal()
		q.enqueue(id)
	}
	// waiting：还在队列里，轮到时 runUpload 读到新的 CloudOp 直接走云端
	return nil
}

// markCloud 给任务分配云端操作 ID 并写进待传记录，关掉用户端再打开也接着往云端传。
func (q *Queue) markCloud(ctx context.Context, id string) (Task, error) {
	q.mu.Lock()
	if err := ctx.Err(); err != nil {
		q.mu.Unlock()
		return Task{}, err
	}
	t := q.tasks[id]
	if t.CloudOp == "" {
		t.CloudOp = newCloudOp()
		q.tasks[id] = t
	}
	q.mu.Unlock()
	q.writeJournal()
	return t, nil
}

// AddCloudUploads 直接往云端传（离线时在「云端」页里上传）。只收文件，不收文件夹。
func (q *Queue) AddCloudUploads(paths []string, tgt UploadTarget) ([]string, error) {
	var ids []string
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			return ids, fmt.Errorf("读不到 %s: %w", p, err)
		}
		if fi.IsDir() {
			return ids, fmt.Errorf("云端上传暂不支持文件夹，请选文件")
		}
		id := q.Add(Task{Kind: "upload", Name: filepath.Base(p), LocalPath: p, Target: tgt, CloudOp: newCloudOp(), CloudPick: true})
		if id == "" {
			return ids, ErrQueueClosed
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// SetJournal 传输记录变化时通知持久化层。回调在队列锁外执行。
func (q *Queue) SetJournal(fn func([]PendingUpload)) {
	q.mu.Lock()
	q.journal = fn
	q.mu.Unlock()
}

// Restore 恢复未完成的传输。手动暂停的保持暂停，其余重新入队。
func (q *Queue) Restore(items []PendingUpload) {
	var ready []string
	for _, it := range items {
		if it.ID == "" || it.LocalPath == "" {
			continue
		}
		name := it.Name
		if name == "" {
			name = filepath.Base(it.LocalPath)
		}
		kind := it.Kind
		if kind == "" {
			kind = "upload"
		}
		switch kind {
		case "upload", "download", "zip", "clouddl", "scancloudzip", "driveup", "drivedl":
		default:
			continue
		}
		server := it.Server
		if server == "" {
			server = q.serverKey()
		}
		t := Task{
			ID: it.ID, Kind: kind, Name: name, LocalPath: it.LocalPath, Target: it.Target,
			Server: server, FileID: it.FileID, VersionID: it.VersionID, DrivePath: it.DrivePath, ProjectID: it.ProjectID,
			ShareID: it.ShareID, Category: it.Category, ZipPath: it.ZipPath,
			FileIDs: append([]string(nil), it.FileIDs...), OpenAfter: it.OpenAfter,
			CloudOp: it.CloudOp, CloudPick: it.CloudPick, CloudFile: it.CloudFile,
			CloudSnapshot: it.CloudSnapshot, CloudSHA: it.CloudSHA, Size: it.Size,
		}
		p := Progress{
			ID: t.ID, Name: name, Kind: TransferKind(kind), State: "waiting", LocalPath: it.LocalPath, DrivePath: it.DrivePath,
			Total: it.Size, Cloud: it.CloudOp != "" || kind == "clouddl",
		}
		switch {
		case TransferKind(kind) == "upload" && !uploadSourceExists(it.LocalPath):
			p.State, p.Message = "failed", "本机文件已不在"
		case it.Paused:
			p.State, p.Message = "paused", "已暂停"
		}
		if q.record(t, p) && p.State == "waiting" {
			ready = append(ready, t.ID)
		}
	}
	q.writeJournal()
	for _, id := range ready {
		q.enqueue(id)
	}
}

// ClearFinished 清掉已完成/失败/取消的条目。
func (q *Queue) ClearFinished() {
	q.mu.Lock()
	defer q.mu.Unlock()
	var kept []string
	for _, id := range q.order {
		p := q.items[id]
		if p == nil {
			continue
		}
		if p.State == "done" || p.State == "failed" || p.State == "canceled" {
			delete(q.items, id)
			delete(q.tasks, id)
			continue
		}
		kept = append(kept, id)
	}
	q.order = kept
}

func (q *Queue) loop() {
	defer q.workers.Done()
	for {
		t, ctx, cancel, ok := q.take()
		if !ok {
			select {
			case <-q.ctx.Done():
				return
			case <-q.wake:
				continue
			}
		}
		err := q.execute(ctx, t)
		cancel()
		q.finish(t, err)
	}
}

// take registers cancellation before waiting for a shared worker slot.
func (q *Queue) take() (Task, context.Context, context.CancelFunc, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.ctx.Err() == nil && len(q.ready) > 0 {
		id := q.ready[0]
		q.ready = q.ready[1:]
		delete(q.queued, id)
		p := q.items[id]
		if p == nil || p.State != "waiting" {
			continue
		}
		ctx, cancel := context.WithCancel(q.ctx)
		q.cancels[id] = cancel
		if len(q.ready) > 0 {
			q.signal()
		}
		return q.tasks[id], ctx, cancel, true
	}
	return Task{}, nil, nil, false
}

func (q *Queue) execute(ctx context.Context, t Task) error {
	if q.holdIfOtherServer(t) {
		return context.Canceled
	}
	if q.slots != nil {
		select {
		case q.slots <- struct{}{}:
			defer func() { <-q.slots }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	q.set(Progress{ID: t.ID, Kind: TransferKind(t.Kind), State: "running"})
	if err := ctx.Err(); err != nil {
		return err
	}
	switch t.Kind {
	case "upload":
		return q.runUpload(ctx, t)
	case "driveup":
		return q.cli.UploadDriveFile(ctx, t.LocalPath, t.DrivePath, t.ID, q.set)
	case "drivedl":
		return q.cli.DownloadDriveFile(ctx, t.DrivePath, t.LocalPath, t.ID, q.set)
	case "clouddl", "scancloudzip":
		if hook := q.cloudHook(); hook != nil {
			return hook.Download(ctx, t, q.set)
		}
		return errors.New("云端不可用")
	case "download":
		if t.VersionID != "" {
			return q.cli.DownloadVersion(ctx, t.VersionID, t.Name, t.LocalPath, t.ID, q.set)
		}
		return q.cli.DownloadFile(ctx, t.FileID, t.Name, t.LocalPath, t.ID, q.set)
	case "zip":
		if t.ShareID != "" && t.ProjectID == "" {
			return q.cli.DownloadScanZip(ctx, t.ShareID, t.Category, t.FileIDs, t.Name, t.LocalPath, t.ID, q.set)
		}
		return q.cli.DownloadProjectZip(ctx, t.ProjectID, t.Category, t.ZipPath, t.FileIDs, t.Name, t.LocalPath, t.ID, q.set)
	default:
		return fmt.Errorf("不支持的传输任务 %q", t.Kind)
	}
}

func (q *Queue) finish(t Task, err error) {
	q.mu.Lock()
	delete(q.cancels, t.ID)
	ps := q.items[t.ID]
	var p Progress
	if ps != nil {
		p = *ps
	}
	openFn := q.opener
	sw := q.switching[t.ID]
	resume := q.resuming[t.ID]
	delete(q.switching, t.ID)
	delete(q.resuming, t.ID)
	closed := q.ctx.Err() != nil
	q.mu.Unlock()

	if closed || ps == nil {
		return
	}
	if resume && p.State == "paused" {
		q.Resume(t.ID)
		return
	}
	if sw && err != nil {
		// 改传云端：直传已被打断，同一个任务重新排队。
		q.set(Progress{ID: t.ID, Name: t.Name, Kind: t.Kind, State: "waiting", Message: "改传云端…", LocalPath: t.LocalPath})
		q.enqueue(t.ID)
		return
	}
	// 传输函数已经报过终态时保留详情。
	if err != nil && p.State == "running" {
		st, msg := "failed", err.Error()
		if errors.Is(err, context.Canceled) {
			st, msg = "canceled", "已取消"
		}
		q.set(Progress{ID: t.ID, Name: t.Name, Kind: t.Kind, State: st, Message: msg})
	} else if err == nil && t.OpenAfter && openFn != nil && p.State == "done" && p.LocalPath != "" {
		if oerr := openFn(p.LocalPath); oerr != nil {
			q.set(Progress{ID: t.ID, Name: t.Name, Kind: t.Kind, State: "done",
				LocalPath: p.LocalPath, Message: "已下载，但无法用默认程序打开，请改用「下载」"})
		}
	}
}

// SetOpener 设置下载完成后的打开方式（在线查看用系统默认程序）。
func (q *Queue) SetOpener(fn func(string) error) {
	q.mu.Lock()
	q.opener = fn
	q.mu.Unlock()
}

// Report 把外部进度写进队列（拖出到资源管理器时用）。
func (q *Queue) Report(p Progress) { q.set(p) }

// BindCancel 让界面的「取消」能停掉外部传输。
func (q *Queue) BindCancel(id string, fn context.CancelFunc) {
	q.mu.Lock()
	if q.ctx.Err() != nil {
		q.mu.Unlock()
		fn()
		return
	}
	q.cancels[id] = fn
	q.mu.Unlock()
}

// UnbindCancel 外部传输结束后摘掉取消函数。
func (q *Queue) UnbindCancel(id string) {
	q.mu.Lock()
	delete(q.cancels, id)
	q.mu.Unlock()
}

// set 更新进度并通知界面。暂停中的取消回报改记为已暂停。
func (q *Queue) set(p Progress) {
	server := q.serverKey()
	q.mu.Lock()
	old := q.items[p.ID]
	t, recorded := q.tasks[p.ID]
	if q.ctx.Err() != nil && (!recorded || old == nil || !pendingState(old.State) || p.State != "done") {
		// 中断期间保留待传记录，只有已经完成的任务可以正常收尾。
		q.mu.Unlock()
		return
	}
	if q.switching[p.ID] && (p.State == "canceled" || p.State == "failed") {
		// 改传云端时我们自己打断了直传：界面上显示「改传云端…」，不是取消或失败
		p.State, p.Message, p.Cloud = "waiting", "改传云端…", true
	}
	if old != nil && old.State == "canceled" {
		// 用户已点取消：传输协程收尾时还会报几次进度（running、context canceled），
		// 不能把界面又翻回「进行中」或「失败」
		q.mu.Unlock()
		return
	}
	if q.pausing[p.ID] && p.State != "done" && p.State != "failed" {
		p.State = "paused"
		p.Message = "已暂停"
		if q.held[p.ID] && old != nil {
			p.Message = old.Message // 保留「属于某储存端，切回后自动继续」
		}
	} else if p.State == "done" || p.State == "canceled" || p.State == "failed" {
		delete(q.pausing, p.ID)
	}
	if old == nil {
		q.order = append(q.order, p.ID)
	} else {
		if p.Name == "" {
			p.Name = old.Name
		}
		if p.LocalPath == "" {
			p.LocalPath = old.LocalPath
		}
		if p.Kind == "" {
			p.Kind = old.Kind
		}
		if p.Total == 0 {
			p.Total = old.Total
		}
		keepDest(&p, old)
	}
	if recorded {
		applyTarget(&p, t.Target)
		server = t.Server
	}
	p.Server = server
	prev := ""
	if old != nil {
		prev = old.State
	}
	cp := p
	q.items[p.ID] = &cp
	changed := prev != p.State
	q.mu.Unlock()
	q.emit(cp)
	if changed && recorded {
		q.writeJournal()
	}
}

func (q *Queue) writeJournal() {
	q.journalMu.Lock()
	defer q.journalMu.Unlock()
	q.mu.Lock()
	fn := q.journal
	q.mu.Unlock()
	if fn != nil {
		fn(q.Pending())
	}
}

// Pending 返回当前队列可恢复的传输记录。
func (q *Queue) Pending() []PendingUpload {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pendingLocked()
}

func pendingState(state string) bool {
	return state == "waiting" || state == "running" || state == "paused"
}

func (q *Queue) pendingLocked() []PendingUpload {
	var out []PendingUpload
	for _, id := range q.order {
		p := q.items[id]
		t, ok := q.tasks[id]
		if !ok || p == nil || !pendingState(p.State) {
			continue
		}
		size := t.Size
		if t.Kind != "clouddl" && p.Total > 0 {
			size = p.Total
		}
		if t.Kind == "upload" && size == 0 {
			if fi, err := os.Stat(t.LocalPath); err == nil {
				size = fi.Size()
			}
		}
		out = append(out, PendingUpload{
			ID: t.ID, Kind: t.Kind, Name: t.Name, LocalPath: t.LocalPath, Size: size, Target: t.Target,
			Paused: p.State == "paused" && !q.held[id], Server: t.Server,
			FileID: t.FileID, VersionID: t.VersionID, DrivePath: t.DrivePath, ProjectID: t.ProjectID,
			ShareID: t.ShareID, Category: t.Category, ZipPath: t.ZipPath,
			FileIDs: append([]string(nil), t.FileIDs...), OpenAfter: t.OpenAfter,
			CloudOp: t.CloudOp, CloudPick: t.CloudPick, CloudFile: t.CloudFile, CloudSnapshot: t.CloudSnapshot, CloudSHA: t.CloudSHA,
		})
	}
	return out
}

func applyTarget(p *Progress, t UploadTarget) {
	if p.ShareID == "" {
		p.ShareID = t.ShareID
	}
	if p.ProjectID == "" {
		p.ProjectID = t.ProjectID
	}
	if p.Category == "" {
		p.Category = t.Category
	}
	if p.RelDir == "" {
		p.RelDir = t.RelDir
	}
	if p.ScanPath == "" {
		p.ScanPath = t.ScanPath
	}
}

func keepDest(p, old *Progress) {
	if old == nil {
		return
	}
	if p.ShareID == "" {
		p.ShareID = old.ShareID
	}
	if p.ProjectID == "" {
		p.ProjectID = old.ProjectID
	}
	if p.Category == "" {
		p.Category = old.Category
	}
	if p.RelDir == "" {
		p.RelDir = old.RelDir
	}
	if p.ScanPath == "" {
		p.ScanPath = old.ScanPath
	}
	if p.DrivePath == "" {
		p.DrivePath = old.DrivePath
	}
}

func (q *Queue) emit(p Progress) {
	if q.notify != nil {
		q.notify(p)
	}
}

// expandFiles 把选中的路径展开成文件列表，目录递归进去。
// 跳过隐藏文件和 Office 的 ~$ 临时文件，避免把一堆垃圾传上去。
func expandFiles(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("读不到 %s: %w", p, err)
		}
		if !fi.IsDir() {
			if keepFile(filepath.Base(p)) {
				out = append(out, p)
			}
			continue
		}
		err = filepath.Walk(p, func(fp string, info os.FileInfo, err error) error {
			if err != nil {
				return nil // 单个子项读不到就跳过，不要毁掉整批
			}
			if !info.IsDir() && keepFile(info.Name()) {
				out = append(out, fp)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

type uploadItem struct {
	Path   string
	RelDir string
}

// UploadItem 展开后的待传文件。
type UploadItem = uploadItem

// ExpandUploads 展开选中路径：所选文件夹名是第一层，文件带相对父目录。
// 空文件夹只出现在 dirs 里。
func ExpandUploads(paths []string) (files []UploadItem, dirs []string, err error) {
	return expandUploads(paths)
}

// expandUploads 展开选中路径：所选文件夹名是第一层，文件带相对父目录。
// 空文件夹只出现在 dirs 里。
func expandUploads(paths []string) (files []uploadItem, dirs []string, err error) {
	seenDir := map[string]bool{}
	addDir := func(rel string) {
		rel = joinRel(rel)
		if rel == "" || seenDir[rel] {
			return
		}
		seenDir[rel] = true
		dirs = append(dirs, rel)
	}
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			return nil, nil, fmt.Errorf("读不到 %s: %w", p, err)
		}
		if !fi.IsDir() {
			if keepFile(filepath.Base(p)) {
				files = append(files, uploadItem{Path: p})
			}
			continue
		}
		rootName := filepath.Base(p)
		addDir(rootName)
		err = filepath.Walk(p, func(fp string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			rel, err := filepath.Rel(p, fp)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if info.IsDir() {
				if rel == "." {
					return nil
				}
				addDir(joinRel(rootName, rel))
				return nil
			}
			if !keepFile(info.Name()) {
				return nil
			}
			parent := filepath.Dir(rel)
			if parent == "." {
				parent = ""
			}
			files = append(files, uploadItem{Path: fp, RelDir: joinRel(rootName, parent)})
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return files, dirs, nil
}

func keepFile(name string) bool {
	if name == "" || name[0] == '.' {
		return false
	}
	if len(name) > 2 && name[:2] == "~$" {
		return false // Office 打开文档时生成的锁文件
	}
	switch name {
	case "Thumbs.db", "desktop.ini", "Desktop.ini":
		return false
	}
	return true
}
