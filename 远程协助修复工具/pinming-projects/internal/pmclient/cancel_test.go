package pmclient

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 大文件「正在比对」时点取消要马上停，不能等整个文件算完哈希
func TestHashFileCtxStopsOnCancel(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.bin")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(512 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err = hashFileCtx(ctx, p, nil)
	if err == nil {
		t.Fatal("取消后应返回错误")
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("取消后过了 %s 才停", el)
	}
}

// 点了取消后，传输协程收尾时的进度回报不能把状态翻回「进行中」或「失败」
func TestCanceledStateIsFinal(t *testing.T) {
	var last []Progress
	q := NewQueue(nil, func(p Progress) { last = append(last, p) })
	q.mu.Lock()
	q.tasks["t1"] = Task{ID: "t1", Kind: "upload", Name: "a"}
	q.mu.Unlock()
	q.set(Progress{ID: "t1", Name: "a", Kind: "upload", State: "running", Done: 10})
	q.Cancel("t1")
	q.set(Progress{ID: "t1", State: "running", Done: 20})
	q.set(Progress{ID: "t1", State: "failed", Message: "context canceled"})
	if st := q.items["t1"].State; st != "canceled" {
		t.Fatalf("取消后状态被改成 %s", st)
	}
	if got := last[len(last)-1].State; got != "canceled" {
		t.Fatalf("界面最后收到的是 %s", got)
	}
}
