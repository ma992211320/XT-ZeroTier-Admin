package pmclient

import "testing"

func TestQueueKeepsUploadDest(t *testing.T) {
	q := NewQueue(nil, nil)
	q.tasks["up"] = Task{
		ID: "up", Kind: "upload",
		Target: UploadTarget{
			ShareID: "share-1", ProjectID: "proj-1", Category: "初审", RelDir: "结算/一审",
		},
	}
	q.set(Progress{ID: "up", Name: "说明.pdf", Kind: "upload", State: "running"})
	q.set(Progress{ID: "up", State: "done", Message: "已上传"})
	list := q.List()
	if len(list) != 1 {
		t.Fatalf("应保留 1 条进度，实际 %d", len(list))
	}
	p := list[0]
	if p.ShareID != "share-1" || p.ProjectID != "proj-1" || p.Category != "初审" || p.RelDir != "结算/一审" {
		t.Fatalf("完成后应保留落点: %+v", p)
	}
	if p.State != "done" || p.Name != "说明.pdf" {
		t.Fatalf("名称和状态应保留: %+v", p)
	}
}

func TestDriveDir(t *testing.T) {
	if got := driveDir("a/b/说明.pdf"); got != "a/b" {
		t.Fatalf("子目录应为 a/b，实际 %q", got)
	}
	if got := driveDir("说明.pdf"); got != "." {
		t.Fatalf("根目录应记为 .，实际 %q", got)
	}
}
