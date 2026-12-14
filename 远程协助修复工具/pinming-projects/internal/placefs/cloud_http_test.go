package placefs

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"pinming-projects/internal/proto"
)

type mockCloudPlace struct {
	*mock
	cloud, denied bool
	requests      []string
	origin        *httptest.Server
}

func (m *mockCloudPlace) CloudListingActive() bool   { return m.cloud }
func (m *mockCloudPlace) CloudFileID(id string) bool { return id == "cloud-revision" }
func (m *mockCloudPlace) OpenCloudRange(ctx context.Context, id, byteRange string) (*http.Response, error) {
	if m.denied {
		return nil, os.ErrPermission
	}
	if id != "cloud-revision" {
		return nil, os.ErrNotExist
	}
	m.requests = append(m.requests, byteRange)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.origin.URL, nil)
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	return m.origin.Client().Do(req)
}

func TestExplorerReadPinsCloudRevisionAcrossReconnect(t *testing.T) {
	_, mock := testFS()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "test.txt", time.Unix(1700000000, 0), strings.NewReader("0123456789"))
	}))
	defer origin.Close()
	m := &mockCloudPlace{mock: mock, cloud: true, origin: origin}
	m.scans["s3|"] = []proto.ScanEntry{{ID: "cloud-revision", Name: "test.txt", Size: 10, ModTime: "2026-12-02T06:00:00Z"}}
	fs := New(m)
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := cloudPlaceHandler{fs: fs, api: m, next: fallback, prefix: "/disk", recent: make(map[string]cloudLease)}
	req := func(method, rng, tag string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/disk/智谷扫描文件/test.txt", nil)
		r.Header.Set("Range", rng)
		r.Header.Set("If-Range", tag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	head := req("HEAD", "", "")
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "10" {
		t.Fatal(head.Result())
	}
	start := req("GET", "bytes=0-3", "")
	if start.Code != 206 || start.Body.String() != "0123" || start.Header().Get("Content-Range") != "bytes 0-3/10" {
		t.Fatal(start.Result(), start.Body.String())
	}
	tag := start.Header().Get("ETag")
	m.cloud = false
	end := req("GET", "bytes=4-9", tag)
	if end.Code != 206 || end.Body.String() != "456789" || end.Header().Get("ETag") != tag {
		t.Fatal(end.Result(), end.Body.String())
	}
	if w := req("GET", "bytes=7-", ""); w.Code != 206 || w.Body.String() != "789" {
		t.Fatal(w.Result(), w.Body.String())
	}
	if w := req("GET", "", ""); w.Code != 299 {
		t.Fatal("new download must use direct after recovery", w.Code)
	}
	if w := req("GET", "bytes=3-6", start.Header().Get("Last-Modified")); w.Code != 206 || w.Body.String() != "3456" {
		t.Fatal(w.Result())
	}
	m.denied = true
	if w := req("GET", "bytes=5-", tag); w.Code != 403 || strings.Contains(w.Body.String(), "56789") {
		t.Fatal(w.Result())
	}
	if w := req("GET", "bytes=5-", "\"xt-scan-obsolete\""); w.Code != 412 {
		t.Fatal(w.Result())
	}
	if n := len(m.requests); n != 5 {
		t.Fatalf("cloud opened %d times", n)
	}
}

func TestCloudContentRangeValidation(t *testing.T) {
	for _, test := range []struct {
		req, resp string
		n         int64
		ok        bool
	}{
		{"bytes=2-", "bytes 2-9/10", 8, true}, {"bytes=2-5", "bytes 2-5/10", 4, true},
		{"bytes=-3", "bytes 7-9/10", 3, true}, {"bytes=2-22", "bytes 2-9/10", 8, true},
		{"bytes=2-", "bytes 0-9/10", 10, false}, {"bytes=2-", "bytes 2-9/11", 8, false},
		{"bytes=2-", "bytes 2-9/10", 6, false}, {"bytes=5-3", "bytes 5-3/10", 0, false},
		{"bytes=1-3,7-8", "bytes 1-3/10", 3, false},
	} {
		if got := validCloudRange(test.req, test.resp, 10, test.n); got != test.ok {
			t.Errorf("%+v got %v", test, got)
		}
	}
}

// A cloud response must be accepted only after authorization succeeds. If
// revoked between listing and GET, neither headers nor body can report success.
func TestExplorerCloudDeniedBeforeSendingHeaders(t *testing.T) {
	_, mock := testFS()
	m := &mockCloudPlace{mock: mock, cloud: true, denied: true}
	m.scans["s3|"] = []proto.ScanEntry{{ID: "cloud-revision", Name: "test.bin", Size: 4}}
	h := cloudPlaceHandler{fs: New(m), api: m, next: http.NotFoundHandler(), recent: make(map[string]cloudLease)}
	r := httptest.NewRequest("GET", "/智谷扫描文件/test.bin", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Result().Body)
	if w.Code != 403 || w.Header().Get("ETag") != "" || len(b) > 30 {
		t.Fatal(w.Result())
	}
}
