package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

func TestScanCloudSnapshotAndIncompleteSource(t *testing.T) {
	area := t.TempDir()
	root := filepath.Join(area, "scans")
	if err := os.MkdirAll(filepath.Join(root, "空目录"), 0700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(area, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateScanShare("公司资料", root)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{st: st, stop: make(chan struct{})}
	put := func(n, txt string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, n), []byte(txt), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("a.txt", "alpha")
	put("empty.txt", "")
	var base string
	// 储存端并行上传，处理函数会并发执行：下面这些状态都在 mu 里读写
	var mu sync.Mutex
	sends := map[string]int{}
	next := 0
	commits := 0
	current := ""
	var rows []pmcloud.ScanEntry
	pending := map[int][]byte{}
	sums := map[int]string{}
	breakAfterEntries := false
	view := func(f func()) { // 测试线程读假网站的状态
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		f()
	}
	assertProgress := func(want string) {
		t.Helper()
		var progress ScanCloudProgress
		err := readScanJSON(scanCloudFilePath(st.Root(), sh.ID, "status"), &progress)
		if err != nil || progress.State != want {
			t.Errorf("progress %q, want %q; read error %v", progress.State, want, err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			var n int
			fmt.Sscanf(r.URL.Path, "/put/%d", &n)
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			pending[n] = b
			mu.Unlock()
			return
		}
		var req struct {
			Count    *int                `json:"entry_count"`
			Share    string              `json:"share_id"`
			Snapshot string              `json:"snapshot"`
			Identity string              `json:"source_identity"`
			Name     string              `json:"name"`
			SHA      string              `json:"sha256"`
			Entries  []pmcloud.ScanEntry `json:"entries"`
			FileID   int                 `json:"file_id"`
			Size     int64               `json:"size"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Share != sh.ID {
			t.Error("wrong share")
		}
		result := map[string]any{}
		mu.Lock()
		defer mu.Unlock()
		switch path.Base(r.URL.Path) {
		case "begin":
			if commits == 0 {
				assertProgress("scanning")
			} else {
				assertProgress("checking")
			}
			if req.Identity == "" {
				t.Error("missing binding")
			}
			current = fmt.Sprintf("%032x", commits+1)
			rows = nil
			result["snapshot"] = current
		case "init":
			next++
			sends[req.Name]++
			sums[next] = req.SHA
			result["file_id"] = next
			result["part_size"] = 16
			result["part_count"] = 1
			result["parts"] = []map[string]any{{"n": 1, "url": fmt.Sprintf("%s/put/%d", base, next)}}
		case "complete":
			if fmt.Sprintf("%x", sha256.Sum256(pending[req.FileID])) != sums[req.FileID] {
				t.Error("submitted wrong bytes")
			}
		case "entries":
			rows = append(rows, req.Entries...)
			if breakAfterEntries {
				if err := os.Rename(root, root+".unplugged"); err != nil {
					t.Error(err)
				}
				breakAfterEntries = false
			}
		case "commit":
			assertProgress("publishing")
			if req.Count == nil || *req.Count != len(rows) {
				t.Errorf("incorrect commit count: %v; actual %d", req.Count, len(rows))
			}
			commits++
			result["published"] = true
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": result})
	}))
	defer server.Close()
	base = server.URL
	api := &pmcloud.Storage{API: pmcloud.API{Base: base, HTTP: server.Client()}, InstallID: "install", Refresh: "test"}
	// 第一次同步还没有已发布的版本；之后每轮都带着网站当前发布的版本
	sync := func(active string) error { return rt.syncScanShare(context.Background(), api, sh.ID, active) }
	run := func() error {
		active := ""
		view(func() { active = current })
		return sync(active)
	}
	if err := sync(""); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 1 || len(rows) != 3 || sends["a.txt"] != 1 || sends["empty.txt"] != 1 {
			t.Fatalf("initial snapshot %d %#v %v", commits, rows, sends)
		}
	})
	if err := run(); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 1 {
			t.Fatal("unchanged tree republished")
		}
	})
	stat, _ := os.Stat(filepath.Join(root, "a.txt"))
	put("a.txt", "omega")
	if err := os.Chtimes(filepath.Join(root, "a.txt"), stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 2 || sends["a.txt"] != 2 {
			t.Fatal("failed to publish replacement with original length and mtime")
		}
	})
	if err := os.Rename(filepath.Join(root, "a.txt"), filepath.Join(root, "rename.txt")); err != nil {
		t.Fatal(err)
	}
	put("b.txt", "beta")
	if err := run(); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 3 || sends["empty.txt"] != 1 || sends["rename.txt"] != 1 {
			t.Fatalf("incorrect incremental %d %v", commits, sends)
		}
		for _, r := range rows {
			if r.Path == "a.txt" {
				t.Fatal("retained deleted path")
			}
		}
	})
	put("b.txt", "beta changed")
	view(func() { breakAfterEntries = true })
	if err := run(); err == nil {
		t.Fatal("published partial scan")
	}
	view(func() {
		if commits != 3 {
			t.Fatalf("published partial scan: %d", commits)
		}
		breakAfterEntries = true
	})
	if err := run(); err == nil {
		t.Fatal("published missing disk")
	}
	view(func() {
		if commits != 3 {
			t.Fatalf("published missing disk: %d", commits)
		}
	})
}
func TestScanCloudDoesNotCompleteChangedSource(t *testing.T) {
	// 小文件走内存、大文件走流式，两条路都不能把传到一半被替换的文件合并进去。
	// 内存这条路靠变更戳认出替换；文件刚写出来时戳按时钟节拍分辨不出节拍内的再次写入，
	// 那种情况要退回流式，所以刚写的和放了一会儿的都测。
	for _, tc := range []struct{ buffered, fresh bool }{{true, false}, {true, true}, {false, false}} {
		t.Run(fmt.Sprintf("buffered=%v fresh=%v", tc.buffered, tc.fresh), func(t *testing.T) {
			defer func(n int64) { scanBufferMax = n }(scanBufferMax)
			if tc.buffered {
				scanBufferMax = 16 << 20
			} else {
				scanBufferMax = 0
			}
			dir := t.TempDir()
			src := filepath.Join(dir, "a")
			if err := os.WriteFile(src, []byte("one"), 0600); err != nil {
				t.Fatal(err)
			}
			stat, _ := os.Stat(src)
			r, _ := os.OpenRoot(dir)
			defer r.Close()
			var base string
			completed := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch path.Base(req.URL.Path) {
				case "init":
					if err := os.WriteFile(src, []byte("two"), 0600); err != nil {
						t.Error(err)
					}
					// Keep the length and restore mtime: only the change stamp (or a
					// second hash, for a file written moments ago) can catch this.
					if err := os.Chtimes(src, time.Now(), stat.ModTime()); err != nil {
						t.Error(err)
					}
					fmt.Fprintf(w, `{"ok":true,"data":{"file_id":9,"part_count":1,"part_size":8,"parts":[{"n":1,"url":"%s/put"}]}}`, base)
				case "put":
					io.Copy(io.Discard, req.Body)
				case "complete":
					completed = true
					io.WriteString(w, `{"ok":true}`)
				}
			}))
			defer srv.Close()
			base = srv.URL
			api := &pmcloud.Storage{API: pmcloud.API{Base: base, HTTP: srv.Client()}}
			if !tc.fresh {
				time.Sleep(scanStampSettle + 20*time.Millisecond) // 等过了两个时钟节拍，变更戳才靠得住
			}
			_, err := uploadScanFile(context.Background(), api, r, "share", "batch", scanCloudFile{Path: "a", Size: 3, MTimeNS: stat.ModTime().UnixNano()})
			if err == nil || completed {
				t.Fatalf("finalized changed source: %v", err)
			}
		})
	}
}

// 首次同步：目录记录先于文件记录，文件多线程并行上传，总文件数报给网站，记录攒批提交，最后全部发布
func TestScanCloudParallelUpload(t *testing.T) {
	defer func(n int) { scanEntryBatch = n }(scanEntryBatch)
	scanEntryBatch = 4 // 记录要分几批才提交得完
	area := t.TempDir()
	root := filepath.Join(area, "scans")
	put := func(n, txt string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, n)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, n), []byte(txt), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var paths []string
	for i := 0; i < 9; i++ {
		p := fmt.Sprintf("%sf%d.txt", []string{"", "a/", "a/b/", "c/"}[i%4], i)
		put(p, strings.Repeat(strconv.Itoa(i), 100+i))
		paths = append(paths, p)
	}
	st, err := store.Open(filepath.Join(area, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateScanShare("并行", root)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{st: st, stop: make(chan struct{})}
	var mu sync.Mutex
	var (
		active, peak int // 正在传的分块请求数，以及峰值
		pending      = map[string][]byte{}
		shas         = map[int]string{} // 文件标识 → 校验值
		finished     = map[string]int{} // 校验值 → 已合并的文件标识
		rows         []pmcloud.ScanEntry
		snapshot     string
		reported     float64
		commits      int
		fresh, reuse int // 登记次数：要新传的 / 网站已有的
	)
	cos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		mu.Lock()
		first := len(pending) == 0 && active == 0
		active++
		if active > peak {
			peak = active
		}
		mu.Unlock()
		if first { // 第一次上传等第二个并发上传到位再放行：串行实现的话会一直等到超时，峰值停在 1
			for {
				mu.Lock()
				enough := active >= 2 || time.Since(start) > 2*time.Second
				mu.Unlock()
				if enough {
					break
				}
				time.Sleep(2 * time.Millisecond)
			}
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		pending[r.URL.Path] = b
		active--
		mu.Unlock()
	}))
	defer cos.Close()
	var base string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Count   *int                `json:"entry_count"`
			Share   string              `json:"share_id"`
			Name    string              `json:"name"`
			SHA     string              `json:"sha256"`
			Entries []pmcloud.ScanEntry `json:"entries"`
			FileID  int                 `json:"file_id"`
			Files   *float64            `json:"file_count"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Share != sh.ID {
			t.Error("wrong share")
		}
		result := map[string]any{}
		mu.Lock()
		defer mu.Unlock()
		switch path.Base(r.URL.Path) {
		case "begin":
			if req.Files != nil {
				reported = *req.Files
			}
			snapshot = fmt.Sprintf("%032x", commits+1)
			rows = nil
			result["snapshot"] = snapshot
		case "init":
			if id, ok := finished[req.SHA]; ok {
				reuse++
				result["file_id"], result["done"] = id, true
				break
			}
			fresh++
			shas[fresh] = req.SHA
			result["file_id"] = fresh
			result["part_size"] = 16 << 20
			result["part_count"] = 1
			result["parts"] = []map[string]any{{"n": 1, "url": fmt.Sprintf("%s/put/%d", base, fresh)}}
		case "complete":
			if sum := fmt.Sprintf("%x", sha256.Sum256(pending[fmt.Sprintf("/put/%d", req.FileID)])); sum != shas[req.FileID] {
				t.Errorf("submitted wrong bytes for file %d", req.FileID)
			}
			finished[shas[req.FileID]] = req.FileID
			result["done"] = true
		case "entries":
			rows = append(rows, req.Entries...)
			if len(req.Entries) > scanEntryBatch {
				t.Errorf("batch of %d exceeds %d", len(req.Entries), scanEntryBatch)
			}
		case "commit":
			lastDir, firstFile := -1, len(rows)
			for i, e := range rows {
				if e.Dir {
					lastDir = i
				} else if i < firstFile {
					firstFile = i
				}
			}
			if lastDir > firstFile {
				t.Errorf("a directory entry came after a file entry: %d > %d", lastDir, firstFile)
			}
			if req.Count == nil || *req.Count != len(rows) {
				t.Errorf("incorrect commit count: %v; actual %d", req.Count, len(rows))
			}
			commits++
			result["published"] = true
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": result})
	}))
	defer site.Close()
	base = cos.URL
	api := &pmcloud.Storage{API: pmcloud.API{Base: site.URL, HTTP: site.Client()}, InstallID: "install", Refresh: "test"}
	run := func(active string) error { return rt.syncScanShare(context.Background(), api, sh.ID, active) }
	view := func(f func()) { // 测试线程读假网站的状态
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		f()
	}
	if err := run(""); err != nil {
		t.Fatal(err)
	}
	var got []string
	view(func() {
		if peak < 2 {
			t.Errorf("uploads did not overlap; peak %d", peak)
		}
		if reported != 9 {
			t.Errorf("file_count reported %v, want 9", reported)
		}
		if commits != 1 || fresh != 9 || reuse != 0 || len(pending) != 9 {
			t.Errorf("first sync: commits %d, fresh %d, reuse %d, uploads %d", commits, fresh, reuse, len(pending))
		}
		for _, e := range rows {
			got = append(got, e.Path)
		}
	})
	sort.Strings(got)
	want := append([]string{"a", "a/b", "c"}, paths...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("published %#v, want %#v", got, want)
	}
	var p ScanCloudProgress
	if err := readScanJSON(scanCloudFilePath(st.Root(), sh.ID, "status"), &p); err != nil || p.State != "ready" || p.Count != 12 || p.Ready != 12 {
		t.Errorf("final progress %+v, %v", p, err)
	}
	// 首次同步中断后重来（还没有发布的版本）：网站已有的内容只登记、不传
	if err := run(""); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 2 || fresh != 9 || reuse != 9 || len(pending) != 9 {
			t.Errorf("resumed sync: commits %d, fresh %d, reuse %d, uploads %d", commits, fresh, reuse, len(pending))
		}
	})
	// 在已发布的版本上增量同步：没变的文件本地直接沿用，连登记都省了
	published := ""
	view(func() { published = snapshot })
	put("a/f1.txt", "changed")
	put("new.txt", "new")
	if err := run(published); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 3 || fresh != 11 || reuse != 9 || len(pending) != 11 {
			t.Errorf("incremental sync: commits %d, fresh %d, reuse %d, uploads %d", commits, fresh, reuse, len(pending))
		}
	})
}

// 首次同步中断后重来：网站留着上一轮的记录（scan/begin 的 previous），储存端先按「路径、大小、修改时间」批量核对，
// 已经登记过的文件直接沿用当时的 file_id，不再打开文件算校验值；没登记的、修改时间变了的照旧逐个处理。
// 网站没有这个接口时退回原来的办法（靠校验值复用，同样不重传）；网站说这一轮已作废就报错。
func TestScanCloudRestartReusesRegisteredEntries(t *testing.T) {
	defer func(n, w int) { scanEntryBatch, scanUploadWorkers = n, w }(scanEntryBatch, scanUploadWorkers)
	scanEntryBatch, scanUploadWorkers = 4, 1 // 记录 4 条提交一批；单线程按路径顺序处理，第一轮登记到哪儿可以确定
	for _, mode := range []string{"reuse", "no-endpoint", "scan-changed"} {
		t.Run(mode, func(t *testing.T) {
			area := t.TempDir()
			root := filepath.Join(area, "scans")
			names := []string{"f0.txt", "a/f1.txt", "a/f2.txt", "a/b/f3.txt", "c/f4.txt", "c/f5.txt", "f6.txt", "a/f7.txt", "f8.txt"}
			put := func(name, txt string) {
				t.Helper()
				p := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(txt), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for i, n := range names {
				put(n, strings.Repeat(strconv.Itoa(i), 100+i))
			}
			st, err := store.Open(filepath.Join(area, "lib"))
			if err != nil {
				t.Fatal(err)
			}
			sh, err := st.CreateScanShare("重来", root)
			if err != nil {
				t.Fatal(err)
			}
			rt := &Runtime{st: st, stop: make(chan struct{})}
			var mu sync.Mutex
			var (
				active, draft, previous string
				gen                     = map[string][]pmcloud.ScanEntry{} // 各代的记录
				files                   = map[int]struct {
					sha  string
					size int64
				}{} // 文件标识 → 校验值、大小
				finished               = map[string]int{} // 校验值 → 已合并的文件标识
				pending                = map[string][]byte{}
				inits                  []string // 本轮调过 scan/init 的路径
				commits, fresh, dedupe int
				reuseCalls, round      int
				failInit               = 9 // 第一轮第 9 个新文件登记失败，这一轮作废
			)
			cos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				mu.Lock()
				pending[r.URL.Path] = b
				mu.Unlock()
			}))
			defer cos.Close()
			var base string
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Share    string          `json:"share_id"`
					Snapshot string          `json:"snapshot"`
					Previous string          `json:"previous"`
					Dir      string          `json:"rel_dir"`
					Name     string          `json:"name"`
					SHA      string          `json:"sha256"`
					Size     int64           `json:"size"`
					FileID   int             `json:"file_id"`
					Raw      json.RawMessage `json:"entries"`
					Count    *int            `json:"entry_count"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
				}
				if req.Share != sh.ID {
					t.Error("wrong share")
				}
				result := map[string]any{}
				mu.Lock()
				defer mu.Unlock()
				switch path.Base(r.URL.Path) {
				case "begin":
					previous = ""
					if draft != "" && draft != active { // 网站留下上一轮没跑完的记录
						previous = draft
					}
					for s := range gen {
						if s != active && s != previous {
							delete(gen, s)
						}
					}
					round++
					draft = fmt.Sprintf("%032x", round)
					gen[draft] = nil
					inits = nil
					result["snapshot"], result["previous"] = draft, previous
				case "reuse":
					reuseCalls++
					if mode == "no-endpoint" { // 老网站：没有这个接口
						w.WriteHeader(404)
						_, _ = w.Write([]byte("<html>404</html>"))
						return
					}
					if mode == "scan-changed" {
						w.WriteHeader(409)
						_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "SCAN_CHANGED", "message": "扫描任务已更新，请重新同步"})
						return
					}
					if req.Snapshot != draft || req.Previous != previous {
						t.Errorf("reuse 用错了批次：%s / %s", req.Snapshot, req.Previous)
					}
					var items []pmcloud.ScanReuseItem
					if err := json.Unmarshal(req.Raw, &items); err != nil {
						t.Error(err)
					}
					ids := make([]int64, len(items))
					for i, it := range items {
						for _, e := range gen[previous] {
							if !e.Dir && e.Path == it.Path && e.MTime == it.MTime && files[int(e.FileID)].size == it.Size {
								ids[i] = e.FileID
							}
						}
					}
					result["file_ids"] = ids
				case "init":
					inits = append(inits, path.Join(req.Dir, req.Name))
					if fresh+1 == failInit {
						failInit = 0
						w.WriteHeader(502)
						_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "CLOUD_ERROR", "message": "云端存储暂时不可用"})
						return
					}
					if id, ok := finished[req.SHA]; ok {
						dedupe++
						result["file_id"], result["done"] = id, true
						break
					}
					fresh++
					files[fresh] = struct {
						sha  string
						size int64
					}{req.SHA, req.Size}
					result["file_id"] = fresh
					result["part_size"] = 16 << 20
					result["part_count"] = 1
					result["parts"] = []map[string]any{{"n": 1, "url": fmt.Sprintf("%s/put/%d", base, fresh)}}
				case "complete":
					if sum := fmt.Sprintf("%x", sha256.Sum256(pending[fmt.Sprintf("/put/%d", req.FileID)])); sum != files[req.FileID].sha {
						t.Errorf("submitted wrong bytes for file %d", req.FileID)
					}
					finished[files[req.FileID].sha] = req.FileID
					result["done"] = true
				case "entries":
					var es []pmcloud.ScanEntry
					if err := json.Unmarshal(req.Raw, &es); err != nil {
						t.Error(err)
					}
					if len(es) > scanEntryBatch {
						t.Errorf("batch of %d exceeds %d", len(es), scanEntryBatch)
					}
					gen[draft] = append(gen[draft], es...)
				case "commit":
					lastDir, firstFile := -1, len(gen[draft])
					for i, e := range gen[draft] {
						if e.Dir {
							lastDir = i
						} else if i < firstFile {
							firstFile = i
						}
					}
					if lastDir > firstFile {
						t.Errorf("a directory entry came after a file entry: %d > %d", lastDir, firstFile)
					}
					if req.Count == nil || *req.Count != len(gen[draft]) {
						t.Errorf("incorrect commit count: %v; actual %d", req.Count, len(gen[draft]))
					}
					commits++
					active, draft = draft, ""
					for s := range gen {
						if s != active {
							delete(gen, s)
						}
					}
					result["published"] = true
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": result})
			}))
			defer site.Close()
			base = cos.URL
			api := &pmcloud.Storage{API: pmcloud.API{Base: site.URL, HTTP: site.Client()}, InstallID: "install", Refresh: "test"}
			run := func() error { return rt.syncScanShare(context.Background(), api, sh.ID, "") }
			view := func(f func()) { // 测试线程读假网站的状态
				t.Helper()
				mu.Lock()
				defer mu.Unlock()
				f()
			}

			// 第一轮：传到第 9 个文件时网站出错，这一轮作废；前 8 个已经传完、登记
			if err := run(); err == nil {
				t.Fatal("第一轮应该在网站出错时中断")
			}
			var registered []pmcloud.ScanEntry
			view(func() {
				for _, e := range gen[draft] {
					if !e.Dir {
						registered = append(registered, e)
					}
				}
				if len(registered) != 8 || fresh != 8 || len(pending) != 8 || commits != 0 {
					t.Errorf("第一轮：登记 %d，新传 %d，上传 %d，发布 %d", len(registered), fresh, len(pending), commits)
				}
			})
			before := map[string]int{} // 第一轮登记的路径 → 文件标识
			for _, e := range registered {
				before[e.Path] = int(e.FileID)
			}
			// 第二轮之前改源目录：登记过的前两个换成同样长度、同样修改时间的内容（储存端要是再去读，校验值就对不上、
			// 得重传）；第三个只改修改时间，内容不变；再加一个新文件
			for _, e := range registered[:2] {
				p := filepath.Join(root, e.Path)
				fi, err := os.Stat(p)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(strings.Repeat("x", int(fi.Size()))), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			{
				p := filepath.Join(root, registered[2].Path)
				fi, err := os.Stat(p)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(p, fi.ModTime().Add(time.Second), fi.ModTime().Add(time.Second)); err != nil {
					t.Fatal(err)
				}
			}
			put("new.txt", "new")

			err = run()
			if mode == "scan-changed" {
				if err == nil {
					t.Fatal("网站说这一轮已作废，应该报错")
				}
				view(func() {
					if commits != 0 || len(pending) != 8 {
						t.Errorf("作废的一轮不该发布、不该传：发布 %d，上传 %d", commits, len(pending))
					}
				})
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			view(func() {
				touched := map[string]bool{}
				for _, p := range inits {
					touched[p] = true
				}
				if mode == "reuse" {
					for _, e := range registered[3:] { // 没变的 5 个：不读、不登记
						if touched[e.Path] {
							t.Errorf("%s 已经登记过、大小和修改时间都没变，不该再读；这一轮的 init：%v", e.Path, inits)
						}
					}
					// 前 3 个改动过的登记文件：换内容的两个直接沿用，不读；只改修改时间的那个读一遍，校验值相同就不传
					if touched[registered[0].Path] || touched[registered[1].Path] || !touched[registered[2].Path] || len(inits) != 3 {
						t.Errorf("这一轮的 init 不对：%v", inits)
					}
					for _, e := range gen[active] {
						if id, ok := before[e.Path]; ok && !e.Dir && int(e.FileID) != id {
							t.Errorf("%s 沿用的文件标识变了：%d → %d", e.Path, id, e.FileID)
						}
					}
					if reuseCalls != 3 || fresh != 10 || dedupe != 1 || len(pending) != 10 || commits != 1 {
						t.Errorf("重来：核对 %d 批，新传 %d，按校验值复用 %d，上传 %d，发布 %d", reuseCalls, fresh, dedupe, len(pending), commits)
					}
					return
				}
				// 没有这个接口：10 个文件都按原来的办法读一遍、登记，内容变过的两个重传，其余按校验值复用
				if reuseCalls == 0 || len(inits) != 10 || fresh != 12 || dedupe != 6 || len(pending) != 12 || commits != 1 {
					t.Errorf("退回逐个处理：核对 %d 次，init %d 个，新传 %d，按校验值复用 %d，上传 %d，发布 %d", reuseCalls, len(inits), fresh, dedupe, len(pending), commits)
				}
			})
		})
	}
}

// 一个文件失败就取消其余上传、不发布；重来时网站已有的内容不重传
func TestScanCloudFailureCancelsUploads(t *testing.T) {
	area := t.TempDir()
	root := filepath.Join(area, "scans")
	const total = 40
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < total; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%02d.txt", i)), []byte(fmt.Sprintf("content %d", i)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(filepath.Join(area, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateScanShare("失败", root)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{st: st, stop: make(chan struct{})}
	var mu sync.Mutex
	var (
		puts, inits, entries, commits int
		shas                          = map[int]string{}
		finished                      = map[string]int{}
		failing                       = true
	)
	cos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		puts++
		mu.Unlock()
	}))
	defer cos.Close()
	var base string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SHA     string              `json:"sha256"`
			Entries []pmcloud.ScanEntry `json:"entries"`
			FileID  int                 `json:"file_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		result := map[string]any{}
		mu.Lock()
		defer mu.Unlock()
		switch path.Base(r.URL.Path) {
		case "begin":
			result["snapshot"] = "batch"
		case "init":
			if id, ok := finished[req.SHA]; ok {
				result["file_id"], result["done"] = id, true
				break
			}
			inits++
			if failing && inits == 5 {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"ok":false,"message":"模拟失败"}`)
				return
			}
			shas[inits] = req.SHA
			result["file_id"] = inits
			result["part_size"] = 16 << 20
			result["part_count"] = 1
			result["parts"] = []map[string]any{{"n": 1, "url": fmt.Sprintf("%s/put/%d", base, inits)}}
		case "complete":
			finished[shas[req.FileID]] = req.FileID
			result["done"] = true
		case "entries":
			entries++
		case "commit":
			commits++
			result["published"] = true
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": result})
	}))
	defer site.Close()
	base = cos.URL
	api := &pmcloud.Storage{API: pmcloud.API{Base: site.URL, HTTP: site.Client()}, InstallID: "install", Refresh: "test"}
	view := func(f func()) { // 测试线程读假网站的状态
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		f()
	}
	err = rt.syncScanShare(context.Background(), api, sh.ID, "")
	if err == nil || !strings.Contains(err.Error(), "模拟失败") {
		t.Fatalf("failed upload not reported: %v", err)
	}
	view(func() {
		if commits != 0 || entries != 0 || puts >= total {
			t.Fatalf("kept uploading after a failure: commits %d, entries %d, uploads %d", commits, entries, puts)
		}
		failing = false
	})
	// 重来：传完的按校验值复用，所以每个文件最多再传一次，外加失败时正在传的那几个
	if err := rt.syncScanShare(context.Background(), api, sh.ID, ""); err != nil {
		t.Fatal(err)
	}
	view(func() {
		if commits != 1 || puts < total || puts > total+scanUploadWorkers {
			t.Errorf("retry: commits %d, uploads %d (want %d..%d)", commits, puts, total, total+scanUploadWorkers)
		}
	})
}
func TestScanCloudMenuInShareTable(t *testing.T) {
	data, err := os.ReadFile("frontend/dist/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`data-act="scancloud"`, "SetScanCloudRetain", "含目录和复用文件", "等待网站确认", "refreshScanCloud"} {
		if !bytes.Contains(data, []byte(s)) {
			t.Error(s)
		}
	}
	root := t.TempDir()
	if err := scanCloudChangeCheck(root, "scan"); err != nil {
		t.Fatal(err)
	}
	if err := writeScanJSON(scanCloudFilePath(root, "scan", "enabled"), true); err != nil {
		t.Fatal(err)
	}
	if err := scanCloudChangeCheck(root, "scan"); err == nil || !strings.Contains(err.Error(), "关闭") {
		t.Fatal(err)
	}
}

func TestScanCloudPreflightReportsOnlyOptedInShares(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	on, err := st.CreateScanShare("开启", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	off, err := st.CreateScanShare("关闭", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeScanJSON(scanCloudFilePath(st.Root(), on.ID, "enabled"), true); err != nil {
		t.Fatal(err)
	}
	rt := Runtime{st: st, stop: make(chan struct{})}
	check := func(detail string) {
		t.Helper()
		var p ScanCloudProgress
		if err := readScanJSON(scanCloudFilePath(st.Root(), on.ID, "status"), &p); err != nil || p.State != "failed" || !strings.Contains(p.Detail, detail) {
			t.Fatalf("missing preflight status: %+v, %v", p, err)
		}
		if _, err := os.Stat(scanCloudFilePath(st.Root(), off.ID, "status")); !os.IsNotExist(err) {
			t.Fatalf("unrelated share got status: %v", err)
		}
	}
	rt.licensePaused.Store(true)
	rt.runScanCloud(context.Background())
	check("许可暂停")
	rt.licensePaused.Store(false)
	rt.runScanCloud(context.Background())
	check("安装授权")
	requested := make(chan struct{})
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) != "retain" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"ok":false,"message":"授权失效"}`)
		close(requested)
	}))
	defer panel.Close()
	if err := st.UpdateSettings(func(c *store.Settings) { c.PanelBase = panel.URL }); err != nil {
		t.Fatal(err)
	}
	if err := license.Save(st.Root(), &license.File{InstallID: "scan-test", RefreshToken: "test-only", Ticket: license.Ticket{InstallID: "scan-test"}}); err != nil {
		t.Fatal(err)
	}
	// No ACL or maintenance task is running. The dedicated loop must start now.
	done := make(chan struct{})
	go func() {
		defer close(done)
		rt.scanCloudLoop()
	}()
	defer func() { close(rt.stop); <-done }()
	select {
	case <-requested:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var p ScanCloudProgress
		if err := readScanJSON(scanCloudFilePath(st.Root(), on.ID, "status"), &p); err == nil && strings.Contains(p.Detail, "授权失效") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	check("授权失效")
}
