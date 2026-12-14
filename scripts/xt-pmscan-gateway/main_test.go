package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const testHost = "demo-1251234567.cos.ap-guangzhou.myqcloud.com"
const testKey = "/pm/9/202612/0123456789abcdef0123456789abcdef-abcdef01"
const testQuery = "?q-signature=test"

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func makeGateway(t *testing.T, body []byte) *gateway {
	t.Helper()
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != testHost || r.URL.Path != testKey || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			return nil, fmt.Errorf("unexpected upstream")
		}
		w := httptest.NewRecorder()
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
		return w.Result(), nil
	})}
	return &gateway{testHost, t.TempDir(), client, make(chan struct{}, 2)}
}
func get(g *gateway, rang string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", testKey+testQuery, nil)
	r.Header.Set("X-Pm-Cos-Host", testHost)
	r.Header.Set("Range", rang)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	return w
}
func TestGatewayFullRangeAndResume(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789"), 100000)
	g := makeGateway(t, body)
	full := get(g, "")
	if full.Code != 200 || !bytes.Equal(full.Body.Bytes(), body) {
		t.Fatal(full.Code, full.Body.Len())
	}
	for _, rng := range []string{"bytes=17-", "bytes=4-93", "bytes=-20"} {
		a, b, _ := wantedRange(rng, int64(len(body)))
		w := get(g, rng)
		if w.Code != 206 || !bytes.Equal(w.Body.Bytes(), body[a:b+1]) || w.Header().Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", a, b, len(body)) {
			t.Fatalf("%s %d", rng, w.Code)
		}
	}
	if w := get(g, "bytes=2000000-"); w.Code != 416 {
		t.Fatal(w.Code)
	}
	if w := get(g, "bytes=0-2,4-5"); w.Code != 416 {
		t.Fatal(w.Code)
	}
	if w := get(makeGateway(t, []byte{}), ""); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal(w.Code)
	}
	if entries, _ := os.ReadDir(g.dir); len(entries) != 0 {
		t.Fatal("temp file still present")
	}
}

type stoppingWriter struct{ header http.Header }

func (w stoppingWriter) Header() http.Header         { return w.header }
func (w stoppingWriter) WriteHeader(int)             {}
func (w stoppingWriter) Write(p []byte) (int, error) { return 0, io.ErrClosedPipe }

func TestCancelAndDiskBound(t *testing.T) {
	body := bytes.Repeat([]byte("d"), 2*window+53)
	g := makeGateway(t, body)
	req := httptest.NewRequest("GET", testKey+testQuery, nil)
	req.Header.Set("X-Pm-Cos-Host", testHost)
	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Error("interrupted body must be aborted")
			}
		}()
		g.ServeHTTP(stoppingWriter{make(http.Header)}, req)
	}()
	if len(g.slots) != 0 {
		t.Fatal("leaked slot")
	}
	if files, _ := os.ReadDir(g.dir); len(files) != 0 {
		t.Fatal("leaked file")
	}
	f, err := os.CreateTemp(g.dir, "bounded")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = spool(bytes.NewReader(body), io.Discard, int64(len(body)), f); err != nil {
		t.Fatal(err)
	}
	st, _ := f.Stat()
	if st.Size() > window {
		t.Fatalf("scratch bytes %d", st.Size())
	}
}
func TestIsolationAndIncorrectRange(t *testing.T) {
	g := makeGateway(t, []byte("abc"))
	for _, path := range []string{"/evil" + testQuery, testKey} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("X-Pm-Cos-Host", testHost)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
	r := httptest.NewRequest("GET", testKey+testQuery, nil)
	r.Header.Set("X-Pm-Cos-Host", "invalid")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	g.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 206, ContentLength: 2, Body: io.NopCloser(strings.NewReader("ab")), Header: http.Header{"Content-Range": []string{"bytes 0-1/3"}}}, nil
	})
	if get(g, "bytes=1-").Code != 502 {
		t.Fatal("invalid range passed")
	}
	g.slots <- struct{}{}
	g.slots <- struct{}{}
	if get(g, "").Code != 503 {
		t.Fatal("should refuse beyond allotted workers")
	}
}

// Exercise the candidate Nginx file verbatim (only replace the isolated socket
// path). PHP device/share checks are exercised separately against SQLite.
func TestNginxInternalFlow(t *testing.T) {
	exe := os.Getenv("NGINX_BIN")
	if exe == "" {
		t.Skip("set NGINX_BIN to validate X-Accel-Redirect")
	}
	d := t.TempDir()
	file := filepath.Join(d, "socket")
	ln, e := net.Listen("unix", file)
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	data := []byte("authorized storage snapshot")
	g := makeGateway(t, data)
	srv := &http.Server{Handler: g}
	go srv.Serve(ln)
	defer srv.Close()
	var guard sync.Mutex
	var auths int
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		guard.Lock()
		auths++
		guard.Unlock()
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "revoked", 403)
			return
		}
		w.Header().Set("X-Accel-Redirect", "/_pmscan_cos/"+testHost+testKey+testQuery)
	}))
	defer auth.Close()
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := listener.Addr().String()
	listener.Close()
	location, e := os.ReadFile("nginx-scan.conf")
	if e != nil {
		t.Fatal(e)
	}
	conf := fmt.Sprintf("daemon off; master_process off; pid %s/pid; error_log %s/error warn; events {} http { access_log off; client_body_temp_path %s/c; proxy_temp_path %s/p; fastcgi_temp_path %s/f; scgi_temp_path %s/s; uwsgi_temp_path %s/u; server { listen %s; location = /download { proxy_pass %s; } %s } }", d, d, d, d, d, d, d, addr, auth.URL, strings.ReplaceAll(string(location), "/run/xt-pmscan/gateway.sock", file))
	cn := filepath.Join(d, "nginx.conf")
	os.WriteFile(cn, []byte(conf), 0600)
	cmd := exec.Command(exe, "-p", d, "-c", cn)
	var log bytes.Buffer
	cmd.Stderr = &log
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			logs, _ := os.ReadFile(filepath.Join(d, "error"))
			t.Log(log.String(), string(logs))
		}
	}()
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	request := func(path, token, rng string) (int, string) {
		r, _ := http.NewRequest("GET", "http://"+addr+path, nil)
		r.Header.Set("Authorization", token)
		r.Header.Set("Range", rng)
		rep, err := client.Do(r)
		if err != nil {
			return 0, ""
		}
		defer rep.Body.Close()
		p, _ := io.ReadAll(rep.Body)
		return rep.StatusCode, string(p)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if c, _ := request("/download", "", ""); c == 403 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Nginx readiness")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, _ := request("/_pmscan_cos/"+testHost+testKey+testQuery, "", ""); code != 404 {
		t.Fatal(code)
	}
	if code, b := request("/download", "Bearer fixture", ""); code != 200 || b != string(data) {
		t.Fatal(code, b)
	}
	if code, b := request("/download", "Bearer fixture", "bytes=11-"); code != 206 || b != string(data[11:]) {
		t.Fatal(code, b)
	}
	if code, _ := request("/download", "Bearer revoked", "bytes=11-"); code != 403 {
		t.Fatal(code)
	}
	guard.Lock()
	if auths < 4 {
		t.Fatal(strconv.Itoa(auths))
	}
	guard.Unlock()
}
