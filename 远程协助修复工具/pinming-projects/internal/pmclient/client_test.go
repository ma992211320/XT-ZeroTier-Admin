package pmclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
)

// 用真实的储存端服务（httptest）跑一遍用户端，验证两端协议对得上。
// 这是最有价值的一层测试：任何一边改坏了协议，这里立刻红。

type env struct {
	t      *testing.T
	srv    *httptest.Server
	st     *store.Store
	cli    *Client
	share  *store.Share
	proj   *store.Project
	secret string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := srv.New(srv.Config{Store: st, Version: "test", AdminToken: "ADM"})
	ts := httptest.NewServer(s.Routes())
	t.Cleanup(ts.Close)

	sh, err := st.CreateShare("A公司", []string{"初审", "终审"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(sh.ID, "示例工程三期", []string{"初审"}, "test")
	if err != nil {
		t.Fatal(err)
	}

	host, portStr, _ := net.SplitHostPort(ts.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	secret := store.NewSecret()
	cfg := &Config{Host: host, Port: port, DeviceID: "fp-test", Secret: secret}

	return &env{t: t, srv: ts, st: st, cli: New(cfg), share: sh, proj: p, secret: secret}
}

// approve 把本机设备注册并批准，带上指定权限。
func (e *env) approve(perm store.Perm) {
	e.t.Helper()
	if _, err := e.cli.Register(); err != nil {
		e.t.Fatalf("注册失败: %v", err)
	}
	if err := e.st.SetDeviceStatus("fp-test", "approved", ""); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SetPerms("fp-test", map[string]store.Perm{e.share.ID: perm}); err != nil {
		e.t.Fatal(err)
	}
}

// asOwner 把测试设备标成这台储存端的管理员，才能看历史版本。
func (e *env) asOwner() {
	e.t.Helper()
	if err := e.st.SetOwnerAccount(7); err != nil {
		e.t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).Unix()
	if err := e.st.SetDeviceIdentity("fp-test", 7, "管理员", until); err != nil {
		e.t.Fatal(err)
	}
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// ---------------------------------------------------------------------------

func TestHelloAndRegisterFlow(t *testing.T) {
	e := newEnv(t)
	rep, err := e.cli.Hello()
	if err != nil {
		t.Fatalf("Hello 失败: %v", err)
	}
	if rep.APIVersion == 0 {
		t.Errorf("Hello 应返回协议版本: %+v", rep)
	}

	rr, err := e.cli.Register()
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if rr.Status != "pending" {
		t.Errorf("首次注册应为 pending，得到 %s", rr.Status)
	}
	// 未批准时列共享应该报「等待批准」，且提示要能看懂
	if _, err := e.cli.Shares(); err == nil {
		t.Error("未批准时不该能列共享")
	} else if !bytes.Contains([]byte(err.Error()), []byte("批准")) {
		t.Errorf("错误提示应说明在等批准，得到 %q", err)
	}
}

func TestBrowseSharesProjectsFiles(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})

	shares, err := e.cli.Shares()
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 || shares[0].Name != "A公司" {
		t.Fatalf("共享列表不对: %+v", shares)
	}
	if !shares[0].CanUpload {
		t.Error("应带上传权限标记")
	}
	if !shares[0].CanCreateProject {
		t.Error("未禁止新建时应可建项目")
	}
	if shares[0].CanDelete {
		t.Error("未勾删除权时不应可删")
	}

	projects, err := e.cli.Projects(e.share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].Name != "示例工程三期" {
		t.Fatalf("项目列表不对: %+v", projects)
	}

	// 新建项目
	np, err := e.cli.CreateProject(e.share.ID, "新项目A", []string{"初审", "终审"}, "")
	if err != nil {
		t.Fatalf("建项目失败: %v", err)
	}
	if len(np.Categories) != 2 {
		t.Errorf("新项目分类不对: %+v", np.Categories)
	}
	if !np.CanRename {
		t.Error("创建人新建的项目应能改名")
	}
	renamed, err := e.cli.RenameProject(np.ID, "已改名")
	if err != nil {
		t.Fatalf("改名失败: %v", err)
	}
	if renamed.Name != "已改名" {
		t.Fatalf("改名结果不对: %+v", renamed)
	}
}

func TestUploadThenDownloadRoundTrip(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})

	// 跨多块，验证分块与进度
	data := bytes.Repeat([]byte("品茗工程资料"), 700000)
	src := writeTemp(t, "施工图.dwg", data)

	var mu sync.Mutex
	var states []string
	var lastDone int64
	onProg := func(p Progress) {
		mu.Lock()
		defer mu.Unlock()
		if len(states) == 0 || states[len(states)-1] != p.State {
			states = append(states, p.State)
		}
		if p.State == "running" && p.Done < lastDone {
			t.Errorf("进度不该倒退: %d -> %d", lastDone, p.Done)
		}
		lastDone = p.Done
	}

	err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	}, "t1", onProg)
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	if states[len(states)-1] != "done" {
		t.Errorf("最终状态应为 done，得到 %v", states)
	}

	files, err := e.cli.Files(e.proj.ID, "初审")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Size != int64(len(data)) {
		t.Fatalf("服务端文件不对: %+v", files)
	}

	// 下载回来比对
	dest := t.TempDir()
	err = e.cli.DownloadFile(context.Background(), files[0].ID, files[0].Name, dest, "t2", nil)
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "施工图.dwg"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("下载内容不一致：%d 字节 vs %d 字节", len(got), len(data))
	}
}

func TestUploadResumesAfterCancel(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})

	data := bytes.Repeat([]byte("x"), store.ChunkSize*3+100)
	src := writeTemp(t, "大文件.bin", data)
	tgt := UploadTarget{ShareID: e.share.ID, ProjectID: e.proj.ID,
		Category: "初审", Overwrite: true}

	// 传完第一块就取消
	ctx, cancel := context.WithCancel(context.Background())
	sentChunks := 0
	err := e.cli.UploadFile(ctx, src, tgt, "r1", func(p Progress) {
		if p.State == "running" && p.Done > 0 && p.Done < p.Total {
			sentChunks++
			if sentChunks >= 1 {
				cancel()
			}
		}
	})
	if err == nil {
		t.Fatal("取消后应返回错误")
	}

	// 重新上传：应当接着传，不是从头来
	resumed := false
	err = e.cli.UploadFile(context.Background(), src, tgt, "r2", func(p Progress) {
		if p.State == "running" && p.Message != "" &&
			bytes.Contains([]byte(p.Message), []byte("续传")) {
			resumed = true
		}
	})
	if err != nil {
		t.Fatalf("续传失败: %v", err)
	}
	if !resumed {
		t.Error("第二次上传应命中续传（服务端已有部分块）")
	}

	files, _ := e.cli.Files(e.proj.ID, "初审")
	if len(files) != 1 || files[0].Size != int64(len(data)) {
		t.Fatalf("续传后文件不完整: %+v", files)
	}
}

func TestUploadCancelDuringChunkReportsCanceled(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})

	data := bytes.Repeat([]byte("y"), store.ChunkSize*2+50)
	src := writeTemp(t, "取消.bin", data)
	tgt := UploadTarget{ShareID: e.share.ID, ProjectID: e.proj.ID,
		Category: "初审", Overwrite: true}

	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var last Progress
	err := e.cli.UploadFile(ctx, src, tgt, "c1", func(p Progress) {
		mu.Lock()
		last = p
		mu.Unlock()
		if p.State == "running" {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("取消后应返回错误")
	}
	mu.Lock()
	defer mu.Unlock()
	if last.State != "canceled" {
		t.Fatalf("传块过程中取消，终态应为 canceled，得到 %s %s", last.State, last.Message)
	}
}

func TestDownloadNeverOverwritesLocalFile(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	src := writeTemp(t, "报告.txt", []byte("服务器上的内容"))
	if err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	}, "u", nil); err != nil {
		t.Fatal(err)
	}
	files, _ := e.cli.Files(e.proj.ID, "初审")

	dest := t.TempDir()
	local := filepath.Join(dest, "报告.txt")
	if err := os.WriteFile(local, []byte("我本地的重要内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.cli.DownloadFile(context.Background(), files[0].ID, "报告.txt", dest, "d", nil); err != nil {
		t.Fatal(err)
	}
	// 本地原文件必须原封不动
	got, _ := os.ReadFile(local)
	if string(got) != "我本地的重要内容" {
		t.Errorf("下载绝不能覆盖本地已有文件，本地内容变成了 %q", got)
	}
	if _, err := os.Stat(filepath.Join(dest, "报告 (2).txt")); err != nil {
		t.Error("重名时应另存为「报告 (2).txt」")
	}
}

func TestReadOnlyClientGetsClearError(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true})
	src := writeTemp(t, "a.txt", []byte("x"))
	err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审",
	}, "t", nil)
	if err == nil {
		t.Fatal("只读设备上传应失败")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("权限")) {
		t.Errorf("提示应说明是权限问题，得到 %q", err)
	}
}

func TestVersionsThroughClient(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	e.asOwner()
	tgt := UploadTarget{ShareID: e.share.ID, ProjectID: e.proj.ID,
		Category: "初审", Overwrite: true}

	for _, content := range []string{"第一版", "第二版内容", "第三版内容更长"} {
		src := writeTemp(t, "说明.txt", []byte(content))
		if err := e.cli.UploadFile(context.Background(), src, tgt, "u", nil); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := e.cli.Files(e.proj.ID, "初审")
	vers, err := e.cli.Versions(files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(vers) != 2 {
		t.Fatalf("应有 2 个历史版本，得到 %d", len(vers))
	}
	if err := e.cli.RestoreVersion(vers[len(vers)-1].ID); err != nil {
		t.Fatalf("还原失败: %v", err)
	}
}

func TestQueueRunsTasksAndReportsProgress(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})

	done := make(chan string, 64)
	q := NewQueue(e.cli, func(p Progress) {
		if p.State == "done" || p.State == "failed" {
			done <- p.State
		}
	})

	dir := t.TempDir()
	for i, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name),
			bytes.Repeat([]byte("x"), 100+i), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 传一个目录，应自动展开成 3 个文件
	ids, err := q.AddUploads([]string{dir}, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 {
		t.Fatalf("目录应展开成 3 个任务，得到 %d", len(ids))
	}

	for i := 0; i < 3; i++ {
		select {
		case st := <-done:
			if st != "done" {
				t.Errorf("任务失败了: %s", st)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("第 %d 个任务超时未完成", i+1)
		}
	}
	root, err := e.cli.Files(e.proj.ID, "初审")
	if err != nil || len(root) != 1 || !root[0].IsDir {
		t.Fatalf("目录应落成同名夹: %+v %v", root, err)
	}
	files, err := e.cli.FilesIn(e.proj.ID, "初审", root[0].Name)
	if err != nil || len(files) != 3 {
		t.Errorf("夹内应有 3 个文件，得到 %d %v %+v", len(files), err, files)
	}

	q.ClearFinished()
	if len(q.List()) != 0 {
		t.Error("清理后队列应为空")
	}
}

func TestQueueWorkersRunInParallel(t *testing.T) {
	if QueueWorkers != 5 {
		t.Fatalf("QueueWorkers = %d", QueueWorkers)
	}
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})

	var mu sync.Mutex
	live := map[string]bool{}
	peak := 0
	done := make(chan struct{}, 8)
	q := NewQueue(e.cli, func(p Progress) {
		mu.Lock()
		if p.State == "running" {
			live[p.ID] = true
			if n := len(live); n > peak {
				peak = n
			}
		}
		if p.State == "done" || p.State == "failed" || p.State == "canceled" {
			delete(live, p.ID)
			if p.State == "done" || p.State == "failed" {
				done <- struct{}{}
			}
		}
		mu.Unlock()
	})

	dir := t.TempDir()
	var paths []string
	for i := 0; i < 5; i++ {
		name := "p" + strconv.Itoa(i) + ".txt"
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), 64*1024+i), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	ids, err := q.AddUploads(paths, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 5 {
		t.Fatalf("应入队 5 个，得到 %d", len(ids))
	}
	for i := 0; i < 5; i++ {
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatalf("第 %d 个任务超时", i+1)
		}
	}
	if peak < 2 {
		t.Fatalf("五路并行峰值应为至少 2，得到 %d", peak)
	}
}

func TestDownloadReportsLocalPath(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	src := writeTemp(t, "说明.pdf", []byte("preview-body"))
	if err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	}, "u", nil); err != nil {
		t.Fatal(err)
	}
	files, err := e.cli.Files(e.proj.ID, "初审")
	if err != nil || len(files) != 1 {
		t.Fatalf("文件列表: %v %v", files, err)
	}
	dest := t.TempDir()
	var last Progress
	if err := e.cli.DownloadFile(context.Background(), files[0].ID, files[0].Name, dest, "d1", func(p Progress) {
		last = p
	}); err != nil {
		t.Fatal(err)
	}
	if last.State != "done" || last.LocalPath == "" {
		t.Fatalf("完成时应带回本地路径: %+v", last)
	}
	if filepath.Base(last.LocalPath) != "说明.pdf" {
		t.Fatalf("本地文件名: %s", last.LocalPath)
	}
	got, err := os.ReadFile(last.LocalPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "preview-body" {
		t.Fatalf("内容不对: %q", got)
	}
}

func TestQueueOpenAfterCallsOpener(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	src := writeTemp(t, "图纸.dwg", []byte("cad"))
	if err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	}, "u", nil); err != nil {
		t.Fatal(err)
	}
	files, _ := e.cli.Files(e.proj.ID, "初审")
	if len(files) != 1 {
		t.Fatal(files)
	}

	done := make(chan Progress, 4)
	q := NewQueue(e.cli, func(p Progress) {
		if p.State == "done" || p.State == "failed" {
			done <- p
		}
	})
	var opened string
	q.SetOpener(func(p string) error {
		opened = p
		return nil
	})
	dest := t.TempDir()
	q.Add(Task{Kind: "download", Name: files[0].Name, FileID: files[0].ID,
		LocalPath: dest, OpenAfter: true})
	select {
	case p := <-done:
		if p.State != "done" {
			t.Fatalf("下载失败: %+v", p)
		}
		if p.LocalPath == "" {
			t.Fatal("队列完成项应带 localPath")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("下载超时")
	}
	// opener 在 done 事件之后调用，稍等一下
	deadline := time.Now().Add(2 * time.Second)
	for opened == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if opened == "" {
		t.Fatal("OpenAfter 应调用 opener")
	}
	got, err := os.ReadFile(opened)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "cad" {
		t.Fatalf("打开的文件内容不对: %q", got)
	}
}

func TestDownloadVersionGetsOldBytes(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	e.asOwner()
	tgt := UploadTarget{ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true}
	if err := e.cli.UploadFile(context.Background(), writeTemp(t, "说明.pdf", []byte("old-ver")), tgt, "u1", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.cli.UploadFile(context.Background(), writeTemp(t, "说明.pdf", []byte("new-version-body")), tgt, "u2", nil); err != nil {
		t.Fatal(err)
	}
	files, _ := e.cli.Files(e.proj.ID, "初审")
	if len(files) != 1 {
		t.Fatalf("应只有当前文件: %+v", files)
	}
	vers, err := e.cli.Versions(files[0].ID)
	if err != nil || len(vers) < 1 {
		t.Fatalf("应有历史版本: %v %v", vers, err)
	}
	dest := t.TempDir()
	if err := e.cli.DownloadVersion(context.Background(), vers[0].ID, "说明.pdf", dest, "dv", nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "说明.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old-ver" {
		t.Fatalf("历史版本内容应为旧字节: %q", got)
	}

	done := make(chan Progress, 4)
	q := NewQueue(e.cli, func(p Progress) {
		if p.State == "done" || p.State == "failed" {
			done <- p
		}
	})
	var opened string
	q.SetOpener(func(p string) error {
		opened = p
		return nil
	})
	q.Add(Task{Kind: "download", Name: "预览.pdf", VersionID: vers[0].ID,
		LocalPath: t.TempDir(), OpenAfter: true})
	select {
	case p := <-done:
		if p.State != "done" {
			t.Fatalf("队列下载历史版本失败: %+v", p)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("下载超时")
	}
	deadline := time.Now().Add(2 * time.Second)
	for opened == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if opened == "" {
		t.Fatal("历史版本 OpenAfter 应调用 opener")
	}
	body, err := os.ReadFile(opened)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "old-ver" {
		t.Fatalf("打开的历史版本内容不对: %q", body)
	}
}

func TestQueueSetKeepsLocalPath(t *testing.T) {
	q := NewQueue(nil, nil)
	q.set(Progress{ID: "1", Name: "a.pdf", Kind: "download", State: "done", LocalPath: "/tmp/a.pdf"})
	q.set(Progress{ID: "1", Kind: "download", State: "done", Message: "已下载，但无法用默认程序打开"})
	list := q.List()
	if len(list) != 1 || list[0].LocalPath != "/tmp/a.pdf" {
		t.Fatalf("后续进度不应丢掉 localPath: %+v", list)
	}
	if list[0].Name != "a.pdf" {
		t.Fatalf("后续进度不应丢掉文件名: %+v", list)
	}
}

func TestScanShareClient(t *testing.T) {
	e := newEnv(t)
	ext := t.TempDir()
	if err := os.WriteFile(filepath.Join(ext, "已有.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	scan, err := e.st.CreateScanShare("智谷扫描文件", ext)
	if err != nil {
		t.Fatal(err)
	}
	e.approve(store.Perm{Download: true, Upload: true})
	if err := e.st.SetPerms("fp-test", map[string]store.Perm{
		e.share.ID: {Download: true, Upload: true},
		scan.ID:    {Download: true, Upload: true},
	}); err != nil {
		t.Fatal(err)
	}

	shares, err := e.cli.Shares()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range shares {
		if s.ID != scan.ID {
			continue
		}
		found = true
		if s.Kind != store.ShareKindScan || s.CanCreateProject || s.ExternalPath != "" {
			t.Fatalf("用户端扫描共享字段不对: %+v", s)
		}
	}
	if !found {
		t.Fatal("新客户端应看到扫描共享")
	}

	ents, err := e.cli.ScanList(scan.ID, "")
	if err != nil || len(ents) != 1 || ents[0].Name != "已有.txt" {
		t.Fatalf("list: %+v %v", ents, err)
	}
	if err := e.cli.ScanMkdir(scan.ID, "", "合同存档"); err != nil {
		t.Fatal(err)
	}
	src := writeTemp(t, "新.pdf", []byte("pdf"))
	if err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: scan.ID, ScanPath: "合同存档", Overwrite: true,
	}, "scan-up", nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(ext, "合同存档", "新.pdf")); err != nil || string(b) != "pdf" {
		t.Fatalf("扫描上传未落到绑定目录: %v %s", err, b)
	}
	if err := e.cli.ScanRename(scan.ID, "合同存档", "新.pdf", "改名.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := e.cli.ScanDelete(ents[0].ID); err == nil {
		t.Fatal("无删除权应失败")
	}
	if err := e.st.SetPerms("fp-test", map[string]store.Perm{
		e.share.ID: {Download: true, Upload: true},
		scan.ID:    {Download: true, Upload: true, Delete: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.cli.ScanDelete(ents[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ext, "已有.txt")); !os.IsNotExist(err) {
		t.Fatal("应已删文件")
	}
}

func TestScanMetadataListsLargeDirectory(t *testing.T) {
	e := newEnv(t)
	ext := t.TempDir()
	if err := os.Mkdir(filepath.Join(ext, "子目录"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ext, "子目录", "nested.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	scan, err := e.st.CreateScanShare("大目录", ext)
	if err != nil {
		t.Fatal(err)
	}
	e.approve(store.Perm{Download: true})
	ents, err := e.cli.ScanListMetadataCtx(context.Background(), scan.ID, "")
	if err == nil || ents != nil {
		t.Fatalf("listing without permission: got %v, %v", ents, err)
	}
	if err := e.st.SetPerms("fp-test", map[string]store.Perm{scan.ID: {Download: true}}); err != nil {
		t.Fatal(err)
	}
	ents, err = e.cli.ScanList(scan.ID, "")
	if err != nil || len(ents) != 1 || ents[0].FileCount != 1 {
		t.Fatalf("regular listing: got %v, %v", ents, err)
	}
	for i := 0; i < store.MaxScanList; i++ {
		if err := os.WriteFile(filepath.Join(ext, fmt.Sprintf("file-%05d.txt", i)), []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ents, err = e.cli.ScanListMetadataCtx(context.Background(), scan.ID, "")
	if err != nil || len(ents) != store.MaxScanList+1 {
		t.Fatalf("metadata listing: got %d entries, %v", len(ents), err)
	}
	dir := ents[len(ents)-1]
	if dir.Name != "子目录" || !dir.IsDir || dir.FileCount != 0 || ents[0].Size != 4 {
		t.Fatalf("metadata entries: first %+v, last %+v", ents[0], dir)
	}
}

func TestScanBrowseAndOnDemandCount(t *testing.T) {
	e := newEnv(t)
	root := t.TempDir()
	const archive = "2 档案 & 资料"
	for _, name := range []string{"10 备份", archive} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, archive, "合同 + 附件.pdf"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	share, err := e.st.CreateScanShare("公司资料", root)
	if err != nil {
		t.Fatal(err)
	}
	e.approve(store.Perm{Download: true})
	if _, err := e.cli.ScanFolderCount(share.ID, archive); err == nil {
		t.Fatal("count succeeded without permission")
	}
	if err := e.st.SetPerms("fp-test", map[string]store.Perm{share.ID: {Download: true}}); err != nil {
		t.Fatal(err)
	}
	items, err := e.cli.ScanBrowse(share.ID, "", "")
	if err != nil || len(items) != 2 || items[0].Name != archive || items[0].FileCount != 0 {
		t.Fatalf("browse must return naturally ordered metadata: %+v, %v", items, err)
	}
	items, err = e.cli.ScanBrowse(share.ID, "", "+ 附件")
	if err != nil || len(items) != 1 || items[0].RelPath != archive {
		t.Fatalf("nested search results: %+v, %v", items, err)
	}
	if count, err := e.cli.ScanFolderCount(share.ID, archive); err != nil || count != 1 {
		t.Fatalf("on-demand count = %d, %v", count, err)
	}
}

func TestExpandUploadsKeepsRelDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "结算资料")
	if err := os.MkdirAll(filepath.Join(dir, "合同"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "合同", "b.docx"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "空夹")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	files, dirs, err := expandUploads([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range files {
		got[filepath.Base(f.Path)] = f.RelDir
	}
	if got["a.pdf"] != "结算资料" || got["b.docx"] != "结算资料/合同" {
		t.Fatalf("RelDir 不对: %v", got)
	}
	wantDir := map[string]bool{"结算资料": true, "结算资料/合同": true, "结算资料/空夹": true}
	for _, d := range dirs {
		delete(wantDir, d)
	}
	if len(wantDir) != 0 {
		t.Fatalf("空夹或祖先未收录: 缺 %v 实际 %v", wantDir, dirs)
	}
}

func TestCategoryRelDirRoundTrip(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	if err := e.cli.MkdirCategory(e.proj.ID, "初审", "", "结算资料"); err != nil {
		t.Fatal(err)
	}
	src := writeTemp(t, "a.pdf", []byte("pdf"))
	if err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", RelDir: "结算资料", Overwrite: true,
	}, "t-rel", nil); err != nil {
		t.Fatal(err)
	}
	root, err := e.cli.Files(e.proj.ID, "初审")
	if err != nil || len(root) != 1 || !root[0].IsDir || root[0].Name != "结算资料" {
		t.Fatalf("根层应是文件夹: %+v %v", root, err)
	}
	sub, err := e.cli.FilesIn(e.proj.ID, "初审", "结算资料")
	if err != nil || len(sub) != 1 || sub[0].Name != "a.pdf" || sub[0].IsDir {
		t.Fatalf("子层文件不对: %+v %v", sub, err)
	}
}

func TestExpandFilesSkipsJunk(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"正常.docx", "~$正常.docx", "Thumbs.db", ".hidden"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := expandFiles([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || filepath.Base(got[0]) != "正常.docx" {
		t.Errorf("应只保留正常文件，得到 %v", got)
	}
}

func TestOpenDownloadAtUsesRange(t *testing.T) {
	e := newEnv(t)
	e.approve(store.Perm{Download: true, Upload: true})
	data := []byte("0123456789abcdefghij")
	src := writeTemp(t, "range.bin", data)
	if err := e.cli.UploadFile(context.Background(), src, UploadTarget{
		ShareID: e.share.ID, ProjectID: e.proj.ID, Category: "初审", Overwrite: true,
	}, "r1", nil); err != nil {
		t.Fatal(err)
	}
	files, err := e.cli.Files(e.proj.ID, "初审")
	if err != nil || len(files) != 1 {
		t.Fatalf("文件: %v %+v", err, files)
	}
	rc, remain, err := e.cli.OpenDownloadAt(context.Background(), files[0].ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "abcdefghij" {
		t.Fatalf("Range 内容不对: %q", got)
	}
	if remain != 10 {
		t.Fatalf("剩余长度应为 10，得到 %d", remain)
	}
}

func TestCallRespectsContextTimeout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":[]}`))
	}))
	defer ts.Close()
	host, portStr, _ := net.SplitHostPort(ts.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	cli := New(&Config{Host: host, Port: port, Secret: "x"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := cli.SharesCtx(ctx)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("应报超时，得到 %v", err)
	}
}

func TestOpenDriveDownloadReadsJSONMessage(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"message":"这是文件夹，不能当文件下载"}`))
	}))
	defer ts.Close()
	host, portStr, _ := net.SplitHostPort(ts.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	cli := New(&Config{Host: host, Port: port, Secret: "x"})
	_, _, err := cli.OpenDriveDownload(context.Background(), "合同/新")
	if err == nil || !strings.Contains(err.Error(), "文件夹") {
		t.Fatalf("应读出中文原因，得到 %v", err)
	}
	if strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("不应再只报 HTTP 码: %v", err)
	}
}

func TestIsUnreachableAndOfflineMessage(t *testing.T) {
	if !IsUnreachable(errors.New("连不上储存端 http://x:7820：连接超时——检查")) {
		t.Fatal("超时应视为下线")
	}
	if !IsUnreachable(errors.New("储存端响应超时，请检查网络后重试")) {
		t.Fatal("短超时应视为下线")
	}
	if !IsUnreachable(errors.New("dial tcp 127.0.0.1:7820: connect: connection refused")) {
		t.Fatal("refused 应视为下线")
	}
	if IsUnreachable(errors.New("储存端协议版本 2，用户端是 1，请把两端升级到同一版本")) {
		t.Fatal("协议版本不应视为下线")
	}
	got := OfflineMessage("192.168.70.101", 7820)
	if got != "储存端已下线（192.168.70.101:7820）" {
		t.Fatalf("OfflineMessage = %q", got)
	}
}

func TestHelloCtxFailsFastWhenDown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	_ = ln.Close()
	cli := New(&Config{Host: host, Port: port, Secret: "x"})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	start := time.Now()
	_, err = cli.HelloCtx(ctx)
	if err == nil {
		t.Fatal("储存端已关应失败")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("应尽快失败，耗时 %v", time.Since(start))
	}
	if !IsUnreachable(err) {
		t.Fatalf("应视为下线: %v", err)
	}
}
