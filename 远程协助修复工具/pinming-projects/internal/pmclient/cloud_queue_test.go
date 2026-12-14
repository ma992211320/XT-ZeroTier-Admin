package pmclient

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeCloud struct {
	mu     sync.Mutex
	down   bool
	usable bool
	ups    []Task
}

func (f *fakeCloud) Usable() bool      { return f.usable }
func (f *fakeCloud) StorageDown() bool { return f.down }
func (f *fakeCloud) Upload(ctx context.Context, t Task, p ProgressFunc) error {
	f.mu.Lock()
	f.ups = append(f.ups, t)
	f.mu.Unlock()
	p(Progress{ID: t.ID, Name: t.Name, Kind: "upload", State: "done", Message: "已传到云端"})
	return nil
}
func (f *fakeCloud) Download(ctx context.Context, t Task, p ProgressFunc) error { return nil }

func deadPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func waitDone(t *testing.T, q *Queue, id string) Progress {
	t.Helper()
	for i := 0; i < 200; i++ {
		q.mu.Lock()
		p := q.items[id]
		q.mu.Unlock()
		if p != nil && (p.State == "done" || p.State == "failed") {
			return *p
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("任务没结束")
	return Progress{}
}

// 已确认储存端连不上：不再试直连，直接走云端；扫描共享不走云端
func TestUploadGoesCloudWhenStorageDown(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(src, []byte("hi"), 0o600)
	cli := New(&Config{Host: "127.0.0.1", Port: deadPort(t), Secret: "s"})
	q := NewQueue(cli, nil)
	var journal []PendingUpload
	q.SetJournal(func(p []PendingUpload) { journal = p })
	fc := &fakeCloud{down: true, usable: true}
	q.SetCloud(fc)

	id := q.Add(Task{Kind: "upload", Name: "a.txt", LocalPath: src, Target: UploadTarget{ShareID: "s1", ProjectID: "p1", Category: "图纸"}})
	if p := waitDone(t, q, id); p.State != "done" {
		t.Fatalf("应走云端完成，实得 %s %s", p.State, p.Message)
	}
	if len(fc.ups) != 1 || len(fc.ups[0].CloudOp) != 32 {
		t.Fatalf("云端上传应带操作 ID: %+v", fc.ups)
	}

	sid := q.Add(Task{Kind: "upload", Name: "b.txt", LocalPath: src, Target: UploadTarget{ShareID: "scan1", ScanPath: "x"}})
	if p := waitDone(t, q, sid); p.State != "failed" {
		t.Fatalf("扫描共享不该走云端: %s", p.State)
	}
	if len(fc.ups) != 1 {
		t.Fatal("扫描共享被转到了云端")
	}
	_ = journal
}

// 还没判定下线、直传时连不上：自动转云端，操作 ID 写进待传记录
func TestUploadFallsBackToCloud(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(src, []byte("hi"), 0o600)
	cli := New(&Config{Host: "127.0.0.1", Port: deadPort(t), Secret: "s"})
	q := NewQueue(cli, nil)
	var mu sync.Mutex
	var journals [][]PendingUpload
	q.SetJournal(func(p []PendingUpload) { mu.Lock(); journals = append(journals, p); mu.Unlock() })
	fc := &fakeCloud{down: false, usable: true}
	q.SetCloud(fc)

	id := q.Add(Task{Kind: "upload", Name: "a.txt", LocalPath: src, Target: UploadTarget{ShareID: "s1", ProjectID: "p1", Category: "图纸"}})
	if p := waitDone(t, q, id); p.State != "done" {
		t.Fatalf("应转云端完成，实得 %s %s", p.State, p.Message)
	}
	if len(fc.ups) != 1 || fc.ups[0].CloudOp == "" {
		t.Fatal("没转到云端")
	}
	op := fc.ups[0].CloudOp
	mu.Lock()
	found := false
	for _, j := range journals {
		for _, it := range j {
			if it.ID == id && it.CloudOp == op {
				found = true
			}
		}
	}
	mu.Unlock()
	if !found {
		t.Fatal("待传记录里没有云端操作 ID，重启后会重新开一次")
	}

	// 云端没开通：照旧失败，不转
	fc2 := &fakeCloud{down: false, usable: false}
	q.SetCloud(fc2)
	id2 := q.Add(Task{Kind: "upload", Name: "c.txt", LocalPath: src, Target: UploadTarget{ShareID: "s1", ProjectID: "p1", Category: "图纸"}})
	if p := waitDone(t, q, id2); p.State != "failed" || len(fc2.ups) != 0 {
		t.Fatalf("没开通云端时应直接失败: %s", p.State)
	}

	// 重启恢复：带着 CloudOp 的记录直接接着往云端传
	q3 := NewQueue(cli, nil)
	fc3 := &fakeCloud{usable: true}
	q3.SetCloud(fc3)
	q3.Restore([]PendingUpload{{ID: "r1", Name: "a.txt", LocalPath: src, Target: UploadTarget{ShareID: "s1", ProjectID: "p1", Category: "图纸"}, CloudOp: op}})
	if p := waitDone(t, q3, "r1"); p.State != "done" || len(fc3.ups) != 1 || fc3.ups[0].CloudOp != op {
		t.Fatalf("恢复后应复用同一个操作 ID: %s %+v", p.State, fc3.ups)
	}
}

// 直传很慢、用户同意改传云端：同一个任务接着走云端，按主动上传（CloudPick）计，界面上不出现失败或取消
func TestSwitchRunningUploadToCloud(t *testing.T) {
	src := filepath.Join(t.TempDir(), "big.bin")
	os.WriteFile(src, make([]byte, 1<<20), 0o600)
	// 只接连接不回话：直传会一直卡着，直到被打断
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	cli := New(&Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Secret: "s"})
	var mu sync.Mutex
	var states []string
	q := NewQueue(cli, func(p Progress) { mu.Lock(); states = append(states, p.State); mu.Unlock() })
	fc := &fakeCloud{usable: true}
	q.SetCloud(fc)
	id := q.Add(Task{Kind: "upload", Name: "big.bin", LocalPath: src, Target: UploadTarget{ShareID: "s1", ProjectID: "p1", Category: "图纸"}})
	for i := 0; i < 200; i++ {
		q.mu.Lock()
		_, running := q.cancels[id]
		q.mu.Unlock()
		if running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := q.SwitchToCloud(id); err != nil {
		t.Fatal(err)
	}
	if p := waitDone(t, q, id); p.State != "done" {
		t.Fatalf("改传云端应完成，实得 %s %s", p.State, p.Message)
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if len(fc.ups) != 1 || !fc.ups[0].CloudPick || fc.ups[0].CloudOp == "" {
		t.Fatalf("应按主动上传传云端: %+v", fc.ups)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, s := range states {
		if s == "failed" || s == "canceled" {
			t.Fatalf("改传过程中不该报失败或取消: %v", states)
		}
	}
	if err := q.SwitchToCloud("nope"); err == nil {
		t.Fatal("不存在的任务应报错")
	}
}
