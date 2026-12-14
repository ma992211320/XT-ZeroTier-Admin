package boxrelayclient

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalAPIUsesVerifiedConnectionsAndReadOnlyPaths(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodGet || req.Header.Get("X-ZT1-Auth") != "testToken123" {
			t.Error("expected a read-only request with the local credential")
		}
		switch req.URL.Path {
		case "/status":
			fmt.Fprint(w, `{"address":"0123456789"}`)
		case "/network":
			fmt.Fprint(w, "[]")
		default:
			t.Error("unexpected management API path")
		}
	}))
	defer server.Close()
	port := uint16(server.Listener.Addr().(*net.TCPAddr).Port)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := queryLocalAPI(ctx, port, []byte("testToken123"), func(net.Conn) bool { return false }); err == nil || requests.Load() != 0 {
		t.Fatal("an unverified endpoint received an HTTP request")
	}
	info, networks, err := queryLocalAPI(ctx, port, []byte("testToken123\r\n"), func(net.Conn) bool { return true })
	if err != nil || !strings.Contains(string(info), "0123456789") || string(networks) != "[]" || requests.Load() != 2 {
		t.Fatalf("read-only local queries failed: %v", err)
	}
}

func TestLocalAPIDoesNotFollowRedirectsOrAcceptOversizedResponses(t *testing.T) {
	var redirects atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
	}))
	defer target.Close()
	serve := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-ZT1-Auth") == "redirect" {
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
			return
		}
		fmt.Fprint(w, strings.Repeat("x", (1<<20)+1))
	}))
	defer serve.Close()
	port := uint16(serve.Listener.Addr().(*net.TCPAddr).Port)
	for _, token := range []string{"redirect", "large"} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _, err := queryLocalAPI(ctx, port, []byte(token), func(net.Conn) bool { return true })
		cancel()
		if err == nil {
			t.Fatalf("accepted rejected response: %s", token)
		}
	}
	if redirects.Load() != 0 {
		t.Fatal("local credential could be sent to a redirect target")
	}
}

func TestOwnsLoopbackRequiresReversedTupleAndServicePID(t *testing.T) {
	b := make([]byte, 28)
	binary.LittleEndian.PutUint32(b[:4], 1)
	binary.LittleEndian.PutUint32(b[4:8], 5)
	binary.BigEndian.PutUint32(b[8:12], 0x7f000001)
	binary.BigEndian.PutUint16(b[12:14], 9993)
	binary.BigEndian.PutUint32(b[16:20], 0x7f000001)
	binary.BigEndian.PutUint16(b[20:22], 52120)
	binary.LittleEndian.PutUint32(b[24:], 400)
	if !ownsLoopback(b, 52120, 9993, 400) ||
		ownsLoopback(b, 52120, 9993, 401) || ownsLoopback(b, 9993, 52120, 400) ||
		ownsLoopback(b[:27], 52120, 9993, 400) {
		t.Fatal("wrong loopback ownership decision")
	}
}
