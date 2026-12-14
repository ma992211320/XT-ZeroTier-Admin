package pmclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type scopedDownloadHook struct {
	started chan Task
	finish  chan struct{}
}

func (*scopedDownloadHook) Usable() bool      { return true }
func (*scopedDownloadHook) StorageDown() bool { return false }
func (*scopedDownloadHook) Upload(context.Context, Task, ProgressFunc) error {
	return fmt.Errorf("unexpected upload")
}

func (h *scopedDownloadHook) Download(ctx context.Context, task Task, report ProgressFunc) error {
	h.started <- task
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-h.finish:
		report(Progress{ID: task.ID, Kind: "download", State: "done"})
		return nil
	}
}

func nextScopedTask(t *testing.T, started <-chan Task) Task {
	t.Helper()
	select {
	case task := <-started:
		return task
	case <-time.After(2 * time.Second):
		t.Fatal("transfer did not start")
		return Task{}
	}
}

func TestScopedQueueSharedLimitAndDetach(t *testing.T) {
	slots := make(chan struct{}, QueueWorkers)
	queue := func(server string) (*Queue, *scopedDownloadHook) {
		q := NewScopedQueue(context.Background(), New(&Config{InstallID: server}), nil, slots)
		h := &scopedDownloadHook{started: make(chan Task, 16), finish: make(chan struct{})}
		q.SetCloud(h)
		t.Cleanup(func() { q.Stop() })
		return q, h
	}
	a, hookA := queue("store-a")
	b, hookB := queue("store-b")
	dir := t.TempDir()
	add := func(q *Queue, id string) {
		t.Helper()
		if got := q.Add(Task{ID: id, Kind: "clouddl", Name: "report.pdf", LocalPath: dir, CloudFile: 23, Size: 8, CloudSHA: "sha"}); got != id {
			t.Fatalf("Add returned %q for %s", got, id)
		}
	}
	for i := 0; i < QueueWorkers-1; i++ {
		add(a, fmt.Sprintf("a-%d", i))
		if got := nextScopedTask(t, hookA.started); got.Server != "store-a" {
			t.Fatalf("wrong owner: %+v", got)
		}
	}
	add(b, "b-inflight")
	if got := nextScopedTask(t, hookB.started); got.Server != "store-b" {
		t.Fatalf("wrong owner: %+v", got)
	}
	add(a, "a-waiting")
	add(a, "a-paused")
	a.Pause("a-paused")
	add(b, "b-waiting")
	select {
	case got := <-hookA.started:
		t.Fatalf("shared worker limit exceeded by %+v", got)
	case got := <-hookB.started:
		t.Fatalf("shared worker limit exceeded by %+v", got)
	case <-time.After(40 * time.Millisecond):
	}

	stopped := make(chan []PendingUpload, 1)
	go func() { stopped <- a.Stop() }()
	select {
	case items := <-stopped:
		if len(items) != QueueWorkers+1 {
			t.Fatalf("lost unfinished tasks: %+v", items)
		}
		for _, it := range items {
			if it.Server != "store-a" || it.Kind != "clouddl" || it.Paused != (it.ID == "a-paused") ||
				it.CloudFile != 23 || it.CloudSHA != "sha" || it.Size != 8 {
				t.Fatalf("bad detached task: %+v", it)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("detach did not cancel work waiting on shared capacity")
	}
	if got := a.Add(Task{Kind: "clouddl"}); got != "" {
		t.Fatalf("detached queue accepted new work: %s", got)
	}
	if got := nextScopedTask(t, hookB.started); got.ID != "b-waiting" {
		t.Fatalf("remaining queue failed to proceed: %+v", got)
	}
	if got := b.Pending(); len(got) != 2 {
		t.Fatalf("closing store-a changed store-b's work: %+v", got)
	}
}

func TestScopedQueueRestoresDurableTaskKinds(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	file := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(file, []byte("upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	items := []PendingUpload{
		{ID: "legacy", Name: "source.txt", LocalPath: file, Size: 6, CloudOp: "legacy-op"},
		{ID: "version", Kind: "download", Name: "version.pdf", VersionID: "version-id", LocalPath: filepath.Join(dir, "new"), Paused: true},
		{ID: "zip", Kind: "zip", Name: "project.zip", ProjectID: "p", ShareID: "s", Category: "work", ZipPath: "reports", FileIDs: []string{"f1", "f2"}, LocalPath: dir, OpenAfter: true},
		{ID: "cloud", Kind: "clouddl", Name: "cloud.dat", LocalPath: dir, CloudFile: 81, Size: 42, CloudSHA: "sha"},
	}
	if err := SavePendingChecked(items); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPending()
	if err != nil || !reflect.DeepEqual(loaded, items) {
		t.Fatalf("pending file changed data: %+v (%v)", loaded, err)
	}
	q := NewScopedQueue(parent, New(&Config{InstallID: "store"}), nil, slots)
	defer q.Stop()
	q.Restore(loaded)
	for i := range items {
		items[i].Server = "store"
	}
	items[0].Kind = "upload"
	if got := q.Stop(); !reflect.DeepEqual(got, items) {
		t.Fatalf("unfinished tasks changed after restore and detach:\n got %+v\nwant %+v", got, items)
	}
}

type scopedFallbackHook struct {
	scopedDownloadHook
	checking chan struct{}
}

func (*scopedFallbackHook) StorageDown() bool { return true }

func (h *scopedFallbackHook) UsableContext(ctx context.Context) bool {
	close(h.checking)
	<-ctx.Done()
	return true
}

func TestScopedQueueDetachDoesNotSwitchUploadToCloud(t *testing.T) {
	q := NewScopedQueue(context.Background(), New(&Config{InstallID: "store"}), nil, nil)
	hook := &scopedFallbackHook{checking: make(chan struct{})}
	q.SetCloud(hook)
	defer q.Stop()
	file := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(file, []byte("upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	q.Add(Task{Kind: "upload", Name: "source.txt", LocalPath: file, Target: UploadTarget{ShareID: "share", ProjectID: "project"}})
	select {
	case <-hook.checking:
	case <-time.After(2 * time.Second):
		t.Fatal("cloud status check did not start")
	}
	items := q.Stop()
	if len(items) != 1 || items[0].CloudOp != "" || items[0].Paused {
		t.Fatalf("detaching changed upload route or resume capability: %+v", items)
	}
}

func TestScopedQueuePauseCancelsFolderPreparation(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/files/mkdir" {
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(3 * time.Second):
			http.Error(w, "cancel never reached storage", http.StatusGatewayTimeout)
		}
	}))
	defer server.Close()
	q := NewScopedQueue(context.Background(), downloadFixtureClient(t, server.URL, "store"), nil, nil)
	defer q.Stop()
	file := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(file, []byte("upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := q.Add(Task{Kind: "upload", LocalPath: file, Target: UploadTarget{ProjectID: "p", Category: "work", RelDir: "nested"}})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("folder preparation did not start")
	}
	q.Pause(id)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("folder preparation did not cancel")
	}
	items := q.Stop()
	if len(items) != 1 || !items[0].Paused {
		t.Fatalf("manually paused upload did not remain paused: %+v", items)
	}
}
