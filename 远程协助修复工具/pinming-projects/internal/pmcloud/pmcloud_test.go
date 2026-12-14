package pmcloud

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestPutPartsAndDownload(t *testing.T) {
	var mu sync.Mutex
	parts := map[int][]byte{}
	expired := false
	cos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("partNumber"))
		if expired {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, "<Error><Code>AccessDenied</Code><Message>Request has Expired</Message></Error>")
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		parts[n] = b
		mu.Unlock()
	}))
	defer cos.Close()

	data := []byte(strings.Repeat("abcdefgh", 3000)) // 24000 字节，块 10000 → 3 块
	src := filepath.Join(t.TempDir(), "src")
	os.WriteFile(src, data, 0o600)
	plan := UploadPlan{FileID: 1, PartSize: 10000, PartCount: 3, Parts: []Part{
		{N: 2, URL: cos.URL + "/k?partNumber=2"}, {N: 3, URL: cos.URL + "/k?partNumber=3"},
	}}
	var seen []int64
	if err := PutParts(context.Background(), src, int64(len(data)), plan, func(n int64) { seen = append(seen, n) }); err != nil {
		t.Fatal(err)
	}
	if string(parts[2]) != string(data[10000:20000]) || string(parts[3]) != string(data[20000:]) || parts[1] != nil {
		t.Fatal("分块内容或范围不对")
	}
	if seen[0] != 10000 || seen[len(seen)-1] != 24000 {
		t.Fatalf("进度不对: %v", seen)
	}
	expired = true
	if err := PutParts(context.Background(), src, int64(len(data)), plan, nil); err != ErrURLExpired {
		t.Fatalf("过期应返回 ErrURLExpired，实得 %v", err)
	}

	// 下载：先只给一半，再按 Range 续上
	sum := sha256.Sum256(data)
	hexSum := hex.EncodeToString(sum[:])
	cut := true
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := 0
		if rg := r.Header.Get("Range"); rg != "" {
			start, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
			w.WriteHeader(http.StatusPartialContent)
		}
		body := data[start:]
		if cut {
			cut = false
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.Write(body[:len(body)/2])
			if hj, ok := w.(http.Hijacker); ok {
				c, _, _ := hj.Hijack()
				c.Close()
			}
			return
		}
		w.Write(body)
	}))
	defer gw.Close()
	dest := filepath.Join(t.TempDir(), "out")
	newReq := func(ctx context.Context) (*http.Request, error) { return http.NewRequestWithContext(ctx, http.MethodGet, gw.URL, nil) }
	if err := Download(context.Background(), gw.Client(), newReq, dest, int64(len(data)), hexSum, nil); err == nil {
		t.Fatal("第一次应中断")
	}
	if err := Download(context.Background(), gw.Client(), newReq, dest, int64(len(data)), hexSum, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != string(data) {
		t.Fatal("续传后内容不对")
	}
	// 校验不符：丢弃
	if err := Download(context.Background(), gw.Client(), newReq, dest+"2", int64(len(data)), strings.Repeat("0", 64), nil); err == nil {
		t.Fatal("校验不符应报错")
	}
	if _, err := os.Stat(dest + "2.part"); !os.IsNotExist(err) {
		t.Fatal("校验不符的临时文件应删掉")
	}
}

func TestAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Error("缺令牌")
		}
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"ok":false,"code":"QUOTA_EXCEEDED","message":"云端空间不够"}`)
	}))
	defer srv.Close()
	c := &Client{API: API{Base: srv.URL, Token: "tok"}, InstallID: "i", DeviceID: "d"}
	_, err := c.UploadInit(context.Background(), UploadReq{OpID: NewOpID()})
	if !IsCode(err, "QUOTA_EXCEEDED") || err.Error() != "云端空间不够" {
		t.Fatalf("业务错误没解出来: %v", err)
	}
}

// 扫描镜像的小文件从内存上传：分块范围与流式上传一致，校验不符要报错
func TestPutScanBufferAndParts(t *testing.T) {
	parts := map[int][]byte{}
	cos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("partNumber"))
		b, _ := io.ReadAll(r.Body)
		parts[n] = b
	}))
	defer cos.Close()
	data := []byte(strings.Repeat("abcdefgh", 3000)) // 24000 字节，块 10000 → 3 块
	sum := sha256.Sum256(data)
	hexSum := hex.EncodeToString(sum[:])
	plan := UploadPlan{FileID: 1, PartSize: 10000, PartCount: 3, Parts: []Part{
		{N: 1, URL: cos.URL + "/k?partNumber=1"}, {N: 2, URL: cos.URL + "/k?partNumber=2"}, {N: 3, URL: cos.URL + "/k?partNumber=3"},
	}}
	want := map[int][]byte{1: data[:10000], 2: data[10000:20000], 3: data[20000:]}
	check := func(step string) {
		t.Helper()
		for n, w := range want {
			if !bytes.Equal(parts[n], w) {
				t.Fatalf("%s：第 %d 块内容不对", step, n)
			}
		}
	}
	if err := PutScanBuffer(context.Background(), data, hexSum, plan); err != nil {
		t.Fatal(err)
	}
	check("内存上传")
	if err := PutScanBuffer(context.Background(), data, strings.Repeat("0", 64), plan); err == nil {
		t.Fatal("校验不符应报错")
	}
	clear(parts)
	src := filepath.Join(t.TempDir(), "src")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := PutScanParts(context.Background(), f, int64(len(data)), hexSum, plan); err != nil {
		t.Fatal(err)
	}
	check("流式上传")
	// 空文件：没有内容可传，地址还是要走一遍
	clear(parts)
	empty := sha256.Sum256(nil)
	if err := PutScanBuffer(context.Background(), nil, hex.EncodeToString(empty[:]), UploadPlan{PartSize: 16 << 20, PartCount: 1, Parts: []Part{{N: 1, URL: cos.URL + "/empty"}}}); err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || len(parts[0]) != 0 {
		t.Fatalf("空文件应传一个空块：%d 块", len(parts))
	}
}

// 开始扫描同步时把总文件数报给网站，网页端据此显示首次同步进度；网站留下上一轮的记录时返回 previous
func TestScanBeginReportsFileCount(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true,"data":{"snapshot":"abc","previous":"prev1"}}`))
	}))
	defer srv.Close()
	s := &Storage{API: API{Base: srv.URL, HTTP: srv.Client()}, InstallID: "i", Refresh: "r"}
	snap, previous, err := s.ScanBegin(context.Background(), "share", "C:/资料", 1234)
	if err != nil || snap != "abc" || previous != "prev1" {
		t.Fatalf("%q %q %v", snap, previous, err)
	}
	if got["file_count"] != float64(1234) || got["share_id"] != "share" || got["source_identity"] != "C:/资料" {
		t.Fatalf("请求不对：%v", got)
	}
}

// 批量核对：一批「路径、大小、修改时间」发给网站，网站逐个回答能不能沿用（0 = 不能）。只报元数据，不带内容
func TestScanReuse(t *testing.T) {
	var got struct {
		ShareID  string `json:"share_id"`
		Snapshot string `json:"snapshot"`
		Previous string `json:"previous"`
		Entries  []struct {
			Path  string `json:"path"`
			Size  int64  `json:"size"`
			MTime int64  `json:"mtime"`
			SHA   string `json:"sha256"`
		} `json:"entries"`
	}
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/software/pmcloud/scan/reuse" {
			t.Errorf("路径不对：%s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		if status != 200 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`<html>404</html>`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":{"file_ids":[7,0,9]}}`))
	}))
	defer srv.Close()
	s := &Storage{API: API{Base: srv.URL, HTTP: srv.Client()}, InstallID: "i", Refresh: "r"}
	items := []ScanReuseItem{{Path: "a.pdf", Size: 10, MTime: 1700000000}, {Path: "b.pdf", Size: 20, MTime: 1700000001}, {Path: "c.pdf", Size: 30, MTime: 1700000002}}
	ids, err := s.ScanReuse(context.Background(), "share", "snap", "prev", items)
	if err != nil || len(ids) != 3 || ids[0] != 7 || ids[1] != 0 || ids[2] != 9 {
		t.Fatalf("%v %v", ids, err)
	}
	if got.ShareID != "share" || got.Snapshot != "snap" || got.Previous != "prev" || len(got.Entries) != 3 || got.Entries[1].Path != "b.pdf" || got.Entries[1].Size != 20 || got.Entries[1].MTime != 1700000001 || got.Entries[1].SHA != "" {
		t.Fatalf("请求不对：%+v", got)
	}
	if _, err := s.ScanReuse(context.Background(), "share", "snap", "prev", nil); err == nil {
		t.Fatal("空批次应该拒绝")
	}
	if _, err := s.ScanReuse(context.Background(), "share", "snap", "prev", make([]ScanReuseItem, 501)); err == nil {
		t.Fatal("超过 500 个应该拒绝")
	}
	// 网站没有这个接口（老网站）：返回的不是 SCAN_CHANGED，调用方会退回逐个处理的办法
	status = 404
	if _, err := s.ScanReuse(context.Background(), "share", "snap", "prev", items); err == nil || IsCode(err, "SCAN_CHANGED") {
		t.Fatalf("404 应该是一个普通错误：%v", err)
	}
	status = 200
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"data":{"file_ids":[7]}}`))
	})
	if _, err := s.ScanReuse(context.Background(), "share", "snap", "prev", items); err == nil {
		t.Fatal("网站少答了应该报错")
	}
}

// 用户端开始上传时要把来由（manual/fallback）带给网站：网站据此决定计不计流量
func TestUploadInitSendsVia(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true,"data":{"file_id":1,"state":"uploading","part_size":8,"parts":[]}}`))
	}))
	defer srv.Close()
	c := &Client{API: API{Base: srv.URL}, InstallID: "i", DeviceID: "d"}
	if _, err := c.UploadInit(context.Background(), UploadReq{Target: Target{ShareID: "s", ProjectID: "p", Category: "c", Name: "a"}, OpID: "o", Size: 1, SHA256: "x", Via: "manual"}); err != nil {
		t.Fatal(err)
	}
	if got["via"] != "manual" {
		t.Fatalf("请求里没带 via：%v", got)
	}
}
