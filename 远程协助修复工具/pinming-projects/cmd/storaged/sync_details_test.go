package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pinming-projects/internal/proto"
)

func TestSyncDetailsProjectRealWorker(t *testing.T) {
	f := newMirrorFixture(t)
	stamp := time.Now().Add(-2 * time.Hour)
	f.write("合同 #%_金额.txt", "old", stamp)
	ctx := context.Background()
	q := SyncDetailQuery{Filter: "all", Limit: 100, Search: "%_"}
	get := func() SyncDetailPage {
		t.Helper()
		p, e := projectSyncDetails(ctx, f.root, f.p.ID, q)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	if v := get(); len(v.Rows) != 0 || v.Note == "" {
		t.Fatal(v)
	}
	if _, e := os.Stat(mirrorIndexPath(f.root, f.p.ID)); !os.IsNotExist(e) {
		t.Fatal("view created an index", e)
	}
	if e := f.run(true); e != nil {
		t.Fatal(e)
	}
	q.Filter = "synced"
	p := get()
	if len(p.Rows) != 1 || p.Rows[0].Path != "图纸/合同 #%_金额.txt" || p.Rows[0].Size != 3 {
		t.Fatal(p)
	}
	q.Filter = "unsynced"
	if len(get().Rows) != 0 {
		t.Fatal("reported an unchanged file")
	}
	f.write("合同 #%_金额.txt", "new", stamp)
	f.failComplete = true
	if err := f.run(true); err == nil {
		t.Fatal("expected incomplete upload")
	}
	q.Filter = "synced"
	if len(get().Rows) != 0 {
		t.Fatal("cloud old revision included")
	}
	q.Filter = "unsynced"
	if got := get(); len(got.Rows) != 1 || got.Rows[0].Reason != "云端仍是旧版本" {
		t.Fatal(got)
	}
	f.failComplete = false
	if e := f.run(true); e != nil {
		t.Fatal(e)
	}
	q.Filter = "synced"
	if len(get().Rows) != 1 || f.puts != 3 {
		t.Fatal("final version missing", f.puts)
	}
}

// This fixture populates the released schema, including trigger side effects,
// before querying through a separate read-only connection just as the UI does.
func indexedDetailProject(t *testing.T, root, id string, paths ...string) *sql.DB {
	t.Helper()
	db, e := mirrorDB(mirrorIndexPath(root, id))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	if _, e = db.Exec(mirrorSchema); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO meta VALUES('full','1'),('remote','changed')"); e != nil {
		t.Fatal(e)
	}
	for _, path := range paths {
		if _, e = db.Exec("INSERT INTO local(path,size,mtime,stamp,sha,observed) VALUES(?,0,1,'s','',1)", path); e != nil {
			t.Fatal(e)
		}
	}
	return db
}

func TestProjectStatusEdgesAndReaders(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "资料 # 100%")
	db := indexedDetailProject(t, root, "123", "a", "b", "c")
	exec := func(q string) {
		t.Helper()
		if _, e := db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	exec("INSERT INTO remote VALUES('b',1,0,'known'),('c',2,8,'prior'),('deleted',3,0,'x'),('held',4,1,'y'); INSERT INTO preserved VALUES('held'); DELETE FROM pending WHERE path='held'")
	for filter, want := range map[string]int{"all": 5, "checking": 2, "unsynced": 3, "synced": 0} {
		p, e := projectSyncDetails(ctx, root, "123", SyncDetailQuery{Limit: 100, Filter: filter})
		if e != nil || len(p.Rows) != want {
			t.Fatal(filter, p, e)
		}
	}
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if _, e = tx.Exec("DELETE FROM local WHERE path='a'"); e != nil {
		t.Fatal(e)
	}
	p, e := projectSyncDetails(ctx, root, "123", SyncDetailQuery{Limit: 100, Filter: "unsynced"})
	if e != nil || len(p.Rows) != 3 {
		t.Fatal("reader blocked or saw uncommitted rows", p, e)
	}
	ro, e := openDetailsDB(mirrorIndexPath(root, "123"))
	if e != nil {
		t.Fatal(e)
	}
	defer ro.Close()
	if _, e = ro.Exec("DELETE FROM local"); e == nil {
		t.Fatal("view connection can write")
	}
}

func TestSharedSyncDetailsThroughApp(t *testing.T) {
	root := t.TempDir()
	indexedDetailProject(t, root, "a", "合同一", "合同二")
	indexedDetailProject(t, root, "b", "合同三", "合同五")
	indexedDetailProject(t, root, "c", "private")
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/projects" || r.URL.Query().Get("shareId") != "sh" {
			t.Error(r.URL)
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []proto.Project{{ID: "c", ShareID: "other", Name: "越界"}, {ID: "a", ShareID: "sh", Name: "项目甲"}, {ID: "b", ShareID: "sh", Name: "项目乙"}, {ID: "off", ShareID: "sh", Name: "未开启"}}})
	}))
	defer service.Close()
	a := NewApp(&Bootstrap{Root: root})
	a.cli.base = service.URL
	a.detailScopes.remember("project", root, true, []string{"a", "b", "c"}, nil)
	q := SyncDetailQuery{Filter: "unsynced", Search: "合同", Limit: 1}
	found := map[string]bool{}
	for i := 0; i < 10; i++ {
		p, e := a.GetSyncDetails("share", "sh", q)
		if e != nil {
			t.Fatal(e)
		}
		if len(p.Rows) != 1 {
			t.Fatal(p)
		}
		row := p.Rows[0]
		key := row.Project + "/" + row.Path
		if found[key] || row.Status != "unsynced" {
			t.Fatal(row)
		}
		found[key] = true
		if p.Next == "" {
			break
		}
		q.After = p.Next
	}
	if len(found) != 4 {
		t.Fatal(found)
	}
	q.After = "*"
	if _, e := a.GetSyncDetails("share", "sh", q); e == nil {
		t.Fatal("malformed cursor")
	}
	if p, e := a.GetSyncDetails("project", "off", SyncDetailQuery{}); e != nil || len(p.Rows) != 0 || p.Note == "" {
		t.Fatal(p, e)
	}
}
