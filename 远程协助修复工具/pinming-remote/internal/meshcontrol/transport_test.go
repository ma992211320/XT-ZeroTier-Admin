package meshcontrol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPinnedControlAddressDoesNotNeedDNSAndKeepsTLSIdentity(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.TLS.ServerName != "example.com" {
			t.Error("SNI changed")
		}
		if r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error("auth missing")
		}
		io.WriteString(w, "ok")
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "https://"))
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		if !strings.HasPrefix(address, "127.0.0.1:") {
			t.Error("resolver/default hostname used", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	transport := Transport("example.com", []string{"127.0.0.1"}, dial)
	transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	defer transport.CloseIdleConnections()
	req, _ := http.NewRequest("GET", "https://example.com:"+port+"/config", nil)
	req.Header.Set("Authorization", "Bearer local-test")
	response, err := (&http.Client{Transport: transport, Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if requests.Load() != 1 {
		t.Fatal("request missing")
	}
	// Pinned IP does not bypass the certificate's hostname check, and auth must
	// never reach a server whose certificate does not cover the control name.
	bad := Transport("wrong.example", []string{"127.0.0.1"}, dial)
	bad.TLSClientConfig = &tls.Config{RootCAs: roots}
	defer bad.CloseIdleConnections()
	req, _ = http.NewRequest("GET", "https://wrong.example:"+port+"/config", nil)
	req.Header.Set("Authorization", "Bearer local-test")
	if response, err = (&http.Client{Transport: bad, Timeout: 3 * time.Second}).Do(req); err == nil {
		response.Body.Close()
		t.Fatal("invalid control TLS accepted")
	}
	if requests.Load() != 1 {
		t.Fatal("auth sent before TLS identity verification")
	}
}
