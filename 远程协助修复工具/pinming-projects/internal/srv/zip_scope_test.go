package srv

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func writeProjRel(t *testing.T, st *store.Store, sh *store.Share, p *store.Project, rel, data string) {
	t.Helper()
	full := filepath.Join(st.Root(), sh.Dir, p.Dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readZip(t *testing.T, h *harness, tok, method, raw string, body io.Reader) (http.Header, int64, map[string]string) {
	t.Helper()
	req, err := http.NewRequest(method, raw, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("打包应成功，得到 %d %s", resp.StatusCode, data)
	}
	if resp.ContentLength >= 0 {
		t.Fatalf("打包不应预知压缩包长度，Content-Length=%d", resp.ContentLength)
	}
	n, err := strconv.ParseInt(resp.Header.Get(proto.HeaderUncompressedSize), 10, 64)
	if err != nil {
		t.Fatalf("缺少未压缩大小：%q", resp.Header.Get(proto.HeaderUncompressedSize))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return resp.Header, n, out
}

func TestDownloadZipScope(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("公司")
	p, err := h.st.CreateProject(sh.ID, "项目甲", []string{"初审", "终审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true}})
	writeProjRel(t, h.st, sh, p, "说明.txt", "root")
	writeProjRel(t, h.st, sh, p, "初审/a.txt", "aaa")
	writeProjRel(t, h.st, sh, p, "初审/其他/x.txt", "xxxx")
	writeProjRel(t, h.st, sh, p, "初审/结算资料/b.txt", "bb")
	writeProjRel(t, h.st, sh, p, "终审/c.txt", "ccccc")

	base := h.srv.URL + "/api/download/zip?projectId=" + url.QueryEscape(p.ID)
	_, total, names := readZip(t, h, tok, http.MethodGet, base, nil)
	if names["说明.txt"] != "root" || names["初审/a.txt"] != "aaa" || names["终审/c.txt"] != "ccccc" {
		t.Fatalf("不带范围应打整个项目：%v", names)
	}
	if names["初审/结算资料/b.txt"] != "bb" || names["初审/其他/x.txt"] != "xxxx" {
		t.Fatalf("整个项目漏了分类内文件：%v", names)
	}
	if total != 3+4+2+5+4 {
		t.Fatalf("未压缩大小应为 18，得到 %d", total)
	}

	_, total, names = readZip(t, h, tok, http.MethodGet, base+"&category="+url.QueryEscape("终审"), nil)
	if len(names) != 1 || names["终审/c.txt"] != "ccccc" {
		t.Fatalf("只传分类应保持旧的包内路径：%v", names)
	}
	if total != 5 {
		t.Fatalf("分类未压缩大小应为 5，得到 %d", total)
	}

	_, total, names = readZip(t, h, tok, http.MethodGet,
		base+"&category="+url.QueryEscape("初审")+"&path="+url.QueryEscape("结算资料"), nil)
	if len(names) != 1 || names["b.txt"] != "bb" {
		t.Fatalf("子路径不应包含兄弟目录：%v", names)
	}
	if total != 2 {
		t.Fatalf("子路径未压缩大小应为 2，得到 %d", total)
	}

	idA := store.EncodeFileID(sh.ID, p.ID, "初审", "a.txt")
	idC := store.EncodeFileID(sh.ID, p.ID, "终审", "c.txt")
	form := url.Values{}
	form.Set("projectId", p.ID)
	form.Add("f", idA)
	form.Add("f", idC)
	_, total, names = readZip(t, h, tok, http.MethodPost, h.srv.URL+"/api/download/zip", strings.NewReader(form.Encode()))
	if len(names) != 2 || names["初审/a.txt"] != "aaa" || names["终审/c.txt"] != "ccccc" {
		t.Fatalf("POST 勾选应只有这两个文件：%v", names)
	}
	if total != 8 {
		t.Fatalf("勾选未压缩大小应为 8，得到 %d", total)
	}

	dirID := store.EncodeFileIDAt(sh.ID, p.ID, "初审", "结算资料", ".")
	q := url.Values{}
	q.Set("projectId", p.ID)
	q.Add("f", dirID)
	_, _, names = readZip(t, h, tok, http.MethodGet, h.srv.URL+"/api/download/zip?"+q.Encode(), nil)
	if len(names) != 1 || names["b.txt"] != "bb" {
		t.Fatalf("文件夹句柄应只含该夹内容：%v", names)
	}

	req, err := http.NewRequest(http.MethodGet, base+"&category="+url.QueryEscape("初审")+"&path="+url.QueryEscape("../终审"), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("越界路径不应打包成功")
	}
}

func TestScanZipSelection(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	ext := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ext, "甲"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ext, "甲", "a.txt"), []byte("aa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ext, "b.txt"), []byte("bbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh, err := h.st.CreateScanShare("扫描", ext)
	if err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("scan", map[string]store.Perm{sh.ID: {Download: true}})
	form := url.Values{}
	form.Set("shareId", sh.ID)
	form.Add("f", store.EncodeScanID(sh.ID, "甲/a.txt"))
	_, total, names := readZip(t, h, tok, http.MethodPost, h.srv.URL+"/api/scan/zip", strings.NewReader(form.Encode()))
	if len(names) != 1 || names["a.txt"] != "aa" {
		t.Fatalf("扫描勾选应只有 a.txt：%v", names)
	}
	if total != 2 {
		t.Fatalf("扫描勾选大小应为 2，得到 %d", total)
	}
}
