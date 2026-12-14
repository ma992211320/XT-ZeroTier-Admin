package pmclient

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestConcurrentStorageDownloadsKeepSeparatePartialsAndFiles(t *testing.T) {
	dir := t.TempDir()
	const name = "report.pdf"
	const request = "GET:/api/download?f=same-id"
	const aData = "first storage file"
	const bData = "second storage file with the same display name"
	aStage := DownloadStagePath(dir, "store-a", request)
	bStage := DownloadStagePath(dir, "store-b", request)
	if aStage == bStage {
		t.Fatal("different storage servers have the same staging file")
	}
	const prefix = 4
	for path, value := range map[string]string{
		aStage: aData[:prefix], filepath.Join(dir, name): "existing file",
		filepath.Join(dir, name+".part"): "old unscoped partial",
	} {
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	arrived := make(chan string, 2)
	release := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	fixture := func(id, data, expectedRange string) *Client {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Range"); got != expectedRange {
				t.Errorf("%s sent Range %q, want %q", id, got, expectedRange)
			}
			arrived <- id
			select {
			case <-release:
				http.ServeContent(w, r, name, time.Time{}, strings.NewReader(data))
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(server.Close)
		return downloadFixtureClient(t, server.URL, id)
	}
	a := fixture("store-a", aData, "bytes=4-")
	b := fixture("store-b", bData, "")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	results := make(chan error, 2)
	go func() { results <- a.DownloadFile(ctx, "same-id", name, dir, "a", nil) }()
	go func() { results <- b.DownloadFile(ctx, "same-id", name, dir, "b", nil) }()
	for i := 0; i < 2; i++ {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("storage requests did not proceed simultaneously")
		}
	}
	close(release)
	released = true
	if err := <-results; err != nil {
		t.Fatal(err)
	}
	if err := <-results; err != nil {
		t.Fatal(err)
	}

	read := func(file string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if read(name) != "existing file" || read(name+".part") != "old unscoped partial" {
		t.Fatal("a download reused or overwrote a preexisting file")
	}
	files := map[string]bool{read("report (2).pdf"): true, read("report (3).pdf"): true}
	if !files[aData] || !files[bData] {
		t.Fatalf("downloads did not retain both independent payloads: %v", files)
	}
}

func TestDownloadRecoversAfterCompletePartialWasNotCommitted(t *testing.T) {
	dir := t.TempDir()
	const data = "already transferred"
	stage := DownloadStagePath(dir, "store", "GET:/api/download?f=id")
	if err := os.WriteFile(stage, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	ranges := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges <- r.Header.Get("Range")
		http.ServeContent(w, r, "file.txt", time.Time{}, strings.NewReader(data))
	}))
	defer server.Close()
	c := downloadFixtureClient(t, server.URL, "store")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.DownloadFile(ctx, "id", "file.txt", dir, "job", nil); err != nil {
		t.Fatal(err)
	}
	if len(ranges) != 2 {
		t.Fatalf("want a range request and a restart, got %d requests", len(ranges))
	}
	if first, second := <-ranges, <-ranges; first != "bytes="+strconv.Itoa(len(data))+"-" || second != "" {
		t.Fatalf("unexpected request ranges: %q, %q", first, second)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "file.txt")); err != nil || string(b) != data {
		t.Fatalf("bad recovered download: %q, %v", b, err)
	}
}

func downloadFixtureClient(t *testing.T, address, id string) *Client {
	t.Helper()
	host, portString, err := net.SplitHostPort(strings.TrimPrefix(address, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portString)
	if err != nil {
		t.Fatal(err)
	}
	return New(&Config{Host: host, Port: port, InstallID: id})
}
