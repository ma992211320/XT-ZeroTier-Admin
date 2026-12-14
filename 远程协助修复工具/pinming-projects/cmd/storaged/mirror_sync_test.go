package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

// A control plane plus a separate loopback object endpoint makes transfer counts
// observable and lets the tests interrupt the same multipart operation.
type mirrorFixture struct {
	mu                        sync.Mutex
	moved                     int
	resumeCompleted           bool
	t                         *testing.T
	root, dir                 string
	rt                        *Runtime
	p                         *store.Project
	api                       *pmcloud.Storage
	objects                   map[int64]pmcloud.MirrorFile
	target                    pmcloud.MirrorFile
	stages                    map[int64]pmcloud.MirrorFile
	putBody                   []byte
	puts, heads, pages, drops int
	inits                     []string
	failComplete              bool
	badPage                   bool
}

func newMirrorFixture(t *testing.T) *mirrorFixture {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sh, err := st.CreateShare("共享", []string{"图纸"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(sh.ID, "项目", []string{"图纸"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := st.CategoryRelPath(sh, p, "图纸", "")
	if err != nil {
		t.Fatal(err)
	}
	f := &mirrorFixture{t: t, root: root, dir: dir, p: p, rt: &Runtime{st: st, stop: make(chan struct{})}, objects: map[int64]pmcloud.MirrorFile{}, stages: map[int64]pmcloud.MirrorFile{}}
	obj := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if err != nil {
			t.Error(err)
		}
		f.puts++
		f.putBody = b
		w.WriteHeader(200)
	}))
	t.Cleanup(obj.Close)
	f.api = &pmcloud.Storage{API: pmcloud.API{Base: "http://site", HTTP: &http.Client{Transport: fakeSite(func(route string, b map[string]any) any {
		f.mu.Lock()
		defer f.mu.Unlock()
		var rows []pmcloud.MirrorFile
		for _, v := range f.objects {
			rows = append(rows, v)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].FileID < rows[j].FileID })
		switch route {
		case "/api/desktop/software/pmcloud/mirror/head":
			f.heads++
			h := sha256.New()
			fmt.Fprintf(h, "pm-mirror-v1\n%s\n", p.ID)
			for _, r := range rows {
				fmt.Fprintf(h, "%d\n", r.FileID)
			}
			return map[string]any{"project_id": p.ID, "protocol": 1, "project_root_files": true, "head": hex.EncodeToString(h.Sum(nil))}
		case "/api/desktop/software/pmcloud/mirror/page":
			f.pages++
			last := int64(0)
			if len(rows) > 0 {
				last = rows[len(rows)-1].FileID
			}
			if rows == nil || f.badPage {
				rows = []pmcloud.MirrorFile{}
			}
			end := int64(0)
			if len(rows) > 0 {
				end = rows[len(rows)-1].FileID
			}
			return map[string]any{"project_id": p.ID, "protocol": 1, "project_root_files": true, "after_id": 0, "upper_id": last, "next_id": end, "has_more": false, "files": rows}
		case "/api/desktop/software/pmcloud/mirror/init":
			f.inits = append(f.inits, b["op_id"].(string))
			if f.resumeCompleted && len(f.inits) > 1 && f.inits[len(f.inits)-2] == f.inits[len(f.inits)-1] {
				f.objects[f.target.FileID] = f.target
				return pmcloud.UploadPlan{FileID: f.target.FileID, State: "ready", Done: true}
			}
			f.target = pmcloud.MirrorFile{Category: b["category"].(string), RelDir: b["rel_dir"].(string), Name: b["name"].(string), Size: int64(b["size"].(float64)), SHA256: b["sha256"].(string), FileID: int64(len(f.inits) + 20)}
			f.stages[f.target.FileID] = f.target
			return pmcloud.UploadPlan{FileID: f.target.FileID, PartCount: 1, PartSize: 1 << 20, Parts: []pmcloud.Part{{N: 1, URL: obj.URL}}}
		case "/api/desktop/software/pmcloud/mirror/complete":
			if f.failComplete {
				return struct{}{}
			}
			target := f.stages[int64(b["file_id"].(float64))]
			for id, r := range f.objects {
				if r.Name == target.Name && r.RelDir == target.RelDir && r.Category == target.Category {
					delete(f.objects, id)
				}
			}
			f.objects[target.FileID] = target
			return map[string]any{"file_id": target.FileID, "state": "ready"}
		case "/api/desktop/software/pmcloud/mirror/move":
			oldID := int64(b["source"].(map[string]any)["file_id"].(float64))
			obj := f.objects[oldID]
			delete(f.objects, oldID)
			obj.Name = b["name"].(string)
			obj.RelDir = b["rel_dir"].(string)
			obj.Category = b["category"].(string)
			obj.FileID = oldID + 100
			f.objects[obj.FileID] = obj
			f.moved++
			return map[string]any{"project_id": p.ID, "protocol": 1, "project_root_files": true, "source_id": oldID, "file": obj}
		case "/api/desktop/software/pmcloud/mirror/drop-page":
			ids := b["file_ids"].([]any)
			for _, id := range ids {
				delete(f.objects, int64(id.(float64)))
			}
			f.drops += len(ids)
			return map[string]any{"project_id": p.ID, "protocol": 1, "project_root_files": true, "accepted": len(ids)}
		default:
			t.Errorf("unexpected request %s", route)
		}
		return nil
	})}}}
	return f
}
func (f *mirrorFixture) write(name, contents string, mtime time.Time) {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	if err := os.WriteFile(p, []byte(contents), 0600); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		f.t.Fatal(err)
	}
}
func (f *mirrorFixture) run(force bool) error {
	return f.rt.mirrorOne(context.Background(), f.api, f.p.ID, nil, force)
}

func TestMirrorRestartReusesStampAndDetectsPreservedMTime(t *testing.T) {
	f := newMirrorFixture(t)
	mtime := time.Now().Add(-time.Hour)
	f.write("a", "old", mtime)
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 1 || string(f.putBody) != "old" {
		t.Fatal("first transfer")
	}
	// New service; settle the remote watermark from the previously confirmed put.
	f.rt = &Runtime{st: f.rt.st, stop: make(chan struct{})}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	pages := f.pages
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 1 || pages != f.pages {
		t.Fatal("unchanged project re-transferred")
	}
	f.write("a", "new", mtime)
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 2 || string(f.putBody) != "new" {
		t.Fatalf("same-size same-time change lost, puts=%d", f.puts)
	}
}

func TestMirrorIncompleteRemoteCannotRevoke(t *testing.T) {
	f := newMirrorFixture(t)
	f.objects[2] = pmcloud.MirrorFile{FileID: 2, Category: "图纸", Name: "x", SHA256: strings.Repeat("a", 64)}
	f.badPage = true
	if err := f.run(true); err == nil || f.drops != 0 {
		t.Fatalf("incomplete page err=%v drops=%d", err, f.drops)
	}
	db, err := f.rt.openMirrorIndex(f.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if s, err := mirrorMeta(context.Background(), db, "remote"); s != "" || err != nil {
		t.Fatalf("accepted partial anchor %q %v", s, err)
	}
}

func TestMirrorProtectsRenamedRootAndSkipsPrivatePaths(t *testing.T) {
	f := newMirrorFixture(t)
	mtime := time.Now().Add(-time.Hour)
	f.write("原件.doc", "a", mtime)
	f.write("原件(1).doc", "b", mtime)
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 1 {
		t.Fatalf("historical file leaked, puts=%d", f.puts)
	}
	proj := filepath.Dir(f.dir)
	if err := os.Rename(proj, proj+"old"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.drops != 0 || len(f.objects) != 1 {
		t.Fatal("replacement disk cleared previous data")
	}
}

func TestMirrorLegacyOperationsPreserved(t *testing.T) {
	f := newMirrorFixture(t)
	mtime := time.Now().Add(-time.Hour)
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("abc")))
	orig := map[string]mirrorCacheItem{filepath.Join(f.dir, "a"): {Size: 3, MTime: mtime.UnixNano(), SHA: sum, OpID: "11111111111111111111111111111111", OpSHA: sum}}
	buf, _ := json.Marshal(orig)
	if err := os.MkdirAll(f.rt.cloudDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.rt.cloudDir("mirror-cache.json"), buf, 0600); err != nil {
		t.Fatal(err)
	}
	f.write("a", "abc", mtime)
	db, err := f.rt.openMirrorLegacy(context.Background())
	if err != nil || db == nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = f.rt.mirrorOne(context.Background(), f.api, f.p.ID, db, true); err != nil {
		t.Fatal(err)
	}
	if len(f.inits) != 1 || f.inits[0] != orig[filepath.Join(f.dir, "a")].OpID {
		t.Fatalf("lost legacy id %v", f.inits)
	}
}

func TestMirrorDoesNotDeleteBeforeUnsettledAddition(t *testing.T) {
	f := newMirrorFixture(t)
	f.objects[3] = pmcloud.MirrorFile{FileID: 3, Category: "图纸", Name: "旧", SHA256: strings.Repeat("9", 64)}
	f.write("新", "new", time.Now())
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.drops != 0 {
		t.Fatal("old copy was removed before new file settled")
	}
}

func TestMirrorRenameWithoutUploadingObjectAgain(t *testing.T) {
	f := newMirrorFixture(t)
	f.write("原图", "drawing", time.Now().Add(-time.Hour))
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(f.dir, "原图"), filepath.Join(f.dir, "新图")); err != nil {
		t.Fatal(err)
	}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 1 || f.moved != 1 || f.drops != 0 || len(f.objects) != 1 {
		t.Fatalf("puts=%d moves=%d deletes=%d objects=%d", f.puts, f.moved, f.drops, len(f.objects))
	}
	for _, r := range f.objects {
		if r.Name != "新图" {
			t.Fatal("wrong target")
		}
	}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 1 || f.moved != 1 {
		t.Fatal("retried confirmed rename")
	}
}

func TestMirrorFailedCompletionRetainsOldAndResumesOperation(t *testing.T) {
	f := newMirrorFixture(t)
	f.failComplete = true
	f.objects[3] = pmcloud.MirrorFile{FileID: 3, Category: "图纸", Name: "旧", SHA256: strings.Repeat("b", 64)}
	f.write("新", "drawing", time.Now().Add(-time.Hour))
	if err := f.run(true); err == nil {
		t.Fatal("considered incomplete upload committed")
	}
	if f.drops != 0 || len(f.objects) != 1 {
		t.Fatal("old data removed")
	}
	f.failComplete = false
	f.resumeCompleted = true
	f.rt = &Runtime{st: f.rt.st, stop: make(chan struct{})}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if len(f.inits) != 2 || f.inits[0] != f.inits[1] || f.puts != 1 || f.drops != 1 {
		t.Fatalf("inits=%v puts=%d drops=%d", f.inits, f.puts, f.drops)
	}
}

func TestMirrorIdleHeadLeaseAndNewService(t *testing.T) {
	f := newMirrorFixture(t)
	if err := f.run(false); err != nil {
		t.Fatal(err)
	}
	initial := f.heads
	if initial != 2 {
		t.Fatalf("expected consistent initial manifest, head requests=%d", initial)
	}
	if err := f.run(false); err != nil {
		t.Fatal(err)
	}
	if f.heads != initial {
		t.Fatal("idle poll rehashed entire server manifest")
	}
	f.rt.mirrorHeadVerified(f.p.ID, time.Now().Add(-mirrorRemoteAuditInterval))
	if err := f.run(false); err != nil {
		t.Fatal(err)
	}
	if f.heads != initial+1 {
		t.Fatal("quiet lease never expired")
	}
	f.rt = &Runtime{st: f.rt.st, stop: make(chan struct{})}
	if err := f.run(false); err != nil {
		t.Fatal(err)
	}
	if f.heads != initial+2 {
		t.Fatal("new service trusted previous service's lease")
	}
}

func TestMirrorMountedCategoryUnavailableKeepsRemote(t *testing.T) {
	f := newMirrorFixture(t)
	f.write("a", "abc", time.Now().Add(-time.Hour))
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.dir, f.dir+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := f.run(true); err == nil {
		t.Fatal("missing configured category considered empty")
	}
	if f.drops != 0 || len(f.objects) != 1 {
		t.Fatal("missing category deleted remote")
	}
}

func TestMirrorWorkersOverlapButStayBounded(t *testing.T) {
	f := newMirrorFixture(t)
	for _, name := range []string{"a", "b", "c", "d"} {
		f.write(name, name, time.Now().Add(-time.Hour))
	}
	var mu sync.Mutex
	active, peak, serial := 0, 0, int64(0)
	second := make(chan struct{})
	transport := fakeSite(func(route string, b map[string]any) any {
		switch route {
		case "/api/desktop/software/pmcloud/mirror/head":
			return map[string]any{"project_id": f.p.ID, "protocol": 1, "project_root_files": true, "head": fmt.Sprintf("%x", sha256.Sum256([]byte("pm-mirror-v1\n"+f.p.ID+"\n")))}
		case "/api/desktop/software/pmcloud/mirror/page":
			return map[string]any{"project_id": f.p.ID, "protocol": 1, "project_root_files": true, "after_id": 0, "upper_id": 0, "next_id": 0, "has_more": false, "files": []any{}}
		case "/api/desktop/software/pmcloud/mirror/init":
			mu.Lock()
			active++
			serial++
			id := serial
			if active > peak {
				peak = active
				if peak == 2 {
					close(second)
				}
			}
			mu.Unlock()
			select {
			case <-second:
			case <-time.After(2 * time.Second):
				t.Error("small file round trips did not overlap")
			}
			mu.Lock()
			active--
			mu.Unlock()
			return pmcloud.UploadPlan{State: "ready", Done: true, FileID: id}
		default:
			t.Errorf("unexpected request %s", route)
		}
		return nil
	})
	f.api.HTTP = &http.Client{Transport: transport}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if peak != 2 || serial != 4 {
		t.Fatalf("peak=%d transfers=%d", peak, serial)
	}
}

func TestMirrorSymlinkDoesNotIncludeExternalFiles(t *testing.T) {
	f := newMirrorFixture(t)
	external := t.TempDir()
	if err := os.WriteFile(filepath.Join(external, "outside"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(f.dir, "link")); err != nil {
		t.Skip(err)
	}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 0 || len(f.inits) != 0 {
		t.Fatal("followed link outside project")
	}
}

func (f *mirrorFixture) projectFile(k, body string) {
	f.t.Helper()
	full := filepath.Join(filepath.Dir(f.dir), filepath.FromSlash(k))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0600); err != nil {
		f.t.Fatal(err)
	}
	ts := time.Now().Add(-time.Hour)
	if err := os.Chtimes(full, ts, ts); err != nil {
		f.t.Fatal(err)
	}
}

func TestMirrorProjectRootScope(t *testing.T) {
	f := newMirrorFixture(t)
	for _, k := range []string{"合同.pdf", "临时资料/其他/会议.doc", "图纸/正式.dwg",
		"图纸/操作记录.txt", "仅存(1).pdf", "合法.part", "合法.tmp",
		store.ActivityLogName, store.SysDir + "/meta.db", "临时资料/" + store.RootVersionDir + "/历史.txt",
		"图纸/正式(1).dwg", ".xt-project-copy-0123456789abcdef.part"} {
		f.projectFile(k, k)
	}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"||合同.pdf": true, "|临时资料/其他|会议.doc": true, "图纸||正式.dwg": true,
		"图纸||操作记录.txt": true, "||仅存(1).pdf": true, "||合法.part": true, "||合法.tmp": true}
	if len(f.objects) != len(want) {
		t.Fatalf("wrong count %d (%+v)", len(f.objects), f.objects)
	}
	for _, row := range f.objects {
		k := strings.Join([]string{row.Category, row.RelDir, row.Name}, "|")
		if !want[k] {
			t.Errorf("unexpected upload %+v", row)
		}
	}
	f.rt = &Runtime{st: f.rt.st, stop: make(chan struct{})}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != len(want) {
		t.Fatalf("restart repeated uploads: %d", f.puts)
	}
}

func TestMirrorProjectRootCategoryTransition(t *testing.T) {
	f := newMirrorFixture(t)
	f.projectFile("部门/文档", "abc")
	f.objects[7] = pmcloud.MirrorFile{FileID: 7, Category: "部门", Name: "文档", Size: 3, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("abc")))}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 0 || f.moved != 1 || f.drops != 0 {
		t.Fatalf("category removed: puts=%d moves=%d drops=%d", f.puts, f.moved, f.drops)
	}
	for _, v := range f.objects {
		if v.Category != "" || v.RelDir != "部门" {
			t.Fatalf("wrong root representation %+v", v)
		}
	}
	if err := f.rt.st.AddCategory(f.p.ID, "部门"); err != nil {
		t.Fatal(err)
	}
	if err := f.run(false); err != nil {
		t.Fatal(err)
	}
	if f.puts != 0 || f.moved != 2 || f.drops != 0 || len(f.objects) != 1 {
		t.Fatalf("registered: puts=%d moves=%d drops=%d", f.puts, f.moved, f.drops)
	}
	for _, v := range f.objects {
		if v.Category != "部门" || v.RelDir != "" {
			t.Fatalf("wrong category representation %+v", v)
		}
	}
}

func TestMirrorRootFileRenamedIntoUnknownFolder(t *testing.T) {
	f := newMirrorFixture(t)
	f.projectFile("预算.xls", "budget")
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(f.dir)
	if err := os.Mkdir(filepath.Join(parent, "新部门"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(parent, "预算.xls"), filepath.Join(parent, "新部门", "新预算.xls")); err != nil {
		t.Fatal(err)
	}
	if err := f.run(true); err != nil {
		t.Fatal(err)
	}
	if f.puts != 1 || f.moved != 1 || f.drops != 0 {
		t.Fatalf("puts=%d moved=%d drops=%d", f.puts, f.moved, f.drops)
	}
	for _, r := range f.objects {
		if r.Category != "" || r.RelDir != "新部门" || r.Name != "新预算.xls" {
			t.Fatalf("%+v", r)
		}
	}
}

func TestMirrorRejectsAmbiguousRootManifest(t *testing.T) {
	f := newMirrorFixture(t)
	sha := fmt.Sprintf("%x", sha256.Sum256(nil))
	f.objects[1] = pmcloud.MirrorFile{FileID: 1, Category: "图纸", Name: "同一文件", SHA256: sha}
	f.objects[2] = pmcloud.MirrorFile{FileID: 2, RelDir: "图纸", Name: "同一文件", SHA256: sha}
	if err := f.run(true); err == nil || f.drops != 0 || len(f.objects) != 2 {
		t.Fatal("ambiguous remote alias used for deletion")
	}
}
