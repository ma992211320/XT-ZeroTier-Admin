package pmcloud

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScanCommitUsesSeparateDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(35 * time.Millisecond)
		io.WriteString(w, `{"ok":true,"data":{"published":true}}`)
	}))
	defer server.Close()
	hc := server.Client()
	hc.Timeout = 5 * time.Millisecond
	s := Storage{API: API{Base: server.URL, HTTP: hc}}
	if err := s.ScanCommit(context.Background(), "share", "snap", 123); err != nil {
		t.Fatal(err)
	}
	if hc.Timeout != 5*time.Millisecond {
		t.Fatal("modified the shared client")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.ScanCommit(ctx, "share", "snap", 123); err == nil {
		t.Fatal("ignored cancellation")
	}
}
