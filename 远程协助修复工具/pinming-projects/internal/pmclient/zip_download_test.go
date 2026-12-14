package pmclient

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"pinming-projects/internal/proto"
)

func TestResponseTotalIgnoresUnknownLength(t *testing.T) {
	resp := &http.Response{Header: make(http.Header), ContentLength: -1}
	resp.Header.Set(proto.HeaderUncompressedSize, "12")
	if got := responseTotal(resp, 4); got != 12 {
		t.Fatalf("应使用未压缩大小 12，得到 %d", got)
	}
	resp.Header.Del(proto.HeaderUncompressedSize)
	if got := responseTotal(resp, 0); got != 0 {
		t.Fatalf("没有长度时应为 0，得到 %d", got)
	}
	resp.ContentLength = 5
	if got := responseTotal(resp, 3); got != 8 {
		t.Fatalf("有 Content-Length 时应加上已有偏移，得到 %d", got)
	}
}

func TestZipHTTPPostsLongSelection(t *testing.T) {
	q := url.Values{}
	q.Set("projectId", "p")
	q.Add("f", "short")
	method, path, body := zipHTTP("/api/download/zip", q)
	if method != http.MethodGet || !strings.Contains(path, "projectId=p") || body != nil {
		t.Fatalf("短查询应走 GET：%s %s %v", method, path, body)
	}
	for i := 0; i < 80; i++ {
		q.Add("f", strings.Repeat("a", 40))
	}
	method, path, body = zipHTTP("/api/download/zip", q)
	if method != http.MethodPost || path != "/api/download/zip" || body == nil {
		t.Fatalf("长查询应走 POST：%s %s %v", method, path, body)
	}
}

func TestDownloadReportsRunningAndNonNegativeTotal(t *testing.T) {
	const payload = "abcdef"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sized") == "1" {
			w.Header().Set(proto.HeaderUncompressedSize, "12")
		}
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte(payload))
	}))
	defer ts.Close()
	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	cli := New(&Config{Host: host, Port: port, Secret: "tok"})

	check := func(path string, want int64) {
		t.Helper()
		var totals []int64
		var first string
		err := cli.download(context.Background(), path, "a.bin", t.TempDir(), "id", func(p Progress) {
			if first == "" {
				first = p.State
			}
			if p.Total < 0 {
				t.Fatalf("进度总数不能为负：%d", p.Total)
			}
			totals = append(totals, p.Total)
		})
		if err != nil {
			t.Fatal(err)
		}
		if first != "running" {
			t.Fatalf("请求发出前应为传输中，得到 %s", first)
		}
		var saw bool
		for _, n := range totals {
			if n == want {
				saw = true
			}
		}
		if !saw {
			t.Fatalf("应出现总数 %d，实际 %v", want, totals)
		}
	}
	check("/x", 0)
	check("/x?sized=1", 12)
}
