package pmcloud

import (
	"context"
	"encoding/json"
	"crypto/sha256"
	"encoding/hex"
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
