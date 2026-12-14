package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/store"
)

type fakeSite func(path string, body map[string]any) any

func (f fakeSite) RoundTrip(r *http.Request) (*http.Response, error) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	data, _ := json.Marshal(map[string]any{"ok": true, "data": f(r.URL.Path, body)})
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{}}, nil
}

// 项目目录读不到（硬盘掉线）时不能把云端副本当成本地已删；文件真删了才撤。
func TestMirrorKeepsCloudWhenDiskMissing(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateShare("项目", []string{"图纸"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(sh.ID, "一号楼", []string{"图纸"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{st: st, stop: make(chan struct{})}
	dir, err := st.CategoryRelPath(sh, p, "图纸", "")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	var remote []pmcloud.MirrorFile
	for i, name := range []string{"a.dwg", "b.dwg"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, old, old)
		sum, _ := pmcloud.FileSHA256(path)
		remote = append(remote, pmcloud.MirrorFile{FileID: int64(i + 1), Category: "图纸", Name: name, Size: int64(len(name)), SHA256: sum})
	}

	var dropped []any
	site := fakeSite(func(path string, body map[string]any) any {
		switch path {
		case "/api/desktop/software/pmcloud/mirror/head":
			return map[string]any{"protocol": 1, "project_root_files": true, "project_id": p.ID, "head": fmt.Sprintf("%x", sha256.Sum256([]byte("pm-mirror-v1\n"+p.ID+"\n1\n2\n")))}
		case "/api/desktop/software/pmcloud/mirror/page":
			return map[string]any{"protocol": 1, "project_root_files": true, "project_id": p.ID, "after_id": 0, "upper_id": 2, "next_id": 2, "has_more": false, "files": remote}
		case "/api/desktop/software/pmcloud/mirror/drop-page":
			dropped = append(dropped, body["file_ids"].([]any)...)
			return map[string]any{"protocol": 1, "project_root_files": true, "project_id": p.ID, "accepted": len(body["file_ids"].([]any))}
		default:
			t.Errorf("意外请求 %s", path)
		}
		return nil
	})
	api := &pmcloud.Storage{API: pmcloud.API{Base: "http://site", HTTP: &http.Client{Transport: site}}}

	// 共享目录整个不见了（拔盘、盘符变了）
	shareDir := st.ProjectPath(sh, p)
	moved := shareDir + ".gone"
	if err := os.Rename(shareDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := rt.mirrorOne(context.Background(), api, p.ID, nil, true); err == nil {
		t.Fatal("项目目录读不到应报错")
	}
	if len(dropped) != 0 {
		t.Fatalf("目录读不到时不该撤副本，撤了 %v", dropped)
	}
	if err := os.Rename(moved, shareDir); err != nil {
		t.Fatal(err)
	}

	// 一切正常时什么都不撤
	if err := rt.mirrorOne(context.Background(), api, p.ID, nil, true); err != nil || len(dropped) != 0 {
		t.Fatalf("正常比对不该撤副本：err=%v dropped=%v", err, dropped)
	}

	// 本地真删了 b.dwg，才撤它
	if err := os.Remove(filepath.Join(dir, "b.dwg")); err != nil {
		t.Fatal(err)
	}
	if err := rt.mirrorOne(context.Background(), api, p.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 1 || dropped[0].(float64) != 2 {
		t.Fatalf("应只撤 b.dwg，实际 %v", dropped)
	}
}

// 机主、副管理员不逐个勾选也全放行，上报给网站的快照要按实际生效的算，
// 否则后来新建的共享在云端（离线）看不到。
func TestAclSnapshotManagersSeeNewShares(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwnerAccount(4); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).Unix()
	for id, acc := range map[string]int{"owner": 4, "member": 9} {
		if _, err := st.Register(id, "PC", "u", "127.0.0.1", "secret-"+id); err != nil {
			t.Fatal(err)
		}
		if err := st.SetDeviceIdentity(id, acc, "", until); err != nil {
			t.Fatal(err)
		}
	}
	sh, err := st.CreateShare("新共享", []string{"图纸"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{st: st}
	_, devices := rt.snapshotAcl()
	got := map[string]map[string]bool{}
	for _, d := range devices {
		got[d.ID] = map[string]bool{"download": d.Perms[sh.ID].Download, "delete": d.Perms[sh.ID].Delete}
	}
	if !got["owner"]["download"] || !got["owner"]["delete"] {
		t.Fatalf("机主应在新共享上全放行：%v", got["owner"])
	}
	if got["member"]["download"] {
		t.Fatal("普通成员没勾选的共享不该放行")
	}
}

func TestFitWindowSize(t *testing.T) {
	if w, h := fitSize(1920, 1080); w != defaultWinW || h != defaultWinH {
		t.Fatalf("大屏应用默认尺寸，得到 %dx%d", w, h)
	}
	if w, h := fitSize(1366, 768); w != 1256 || h != 706 {
		t.Fatalf("小屏应缩到 92%%，得到 %dx%d", w, h)
	}
}
