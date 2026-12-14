package boxrelaystream

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func tlsStreamFixture(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	c := NewClient(server.URL + "/stream")
	certs := x509.NewCertPool()
	certs.AddCert(server.Certificate())
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: certs}
	c.ws.TLSClientConfig = cfg
	c.http.Transport.(*http.Transport).TLSClientConfig = cfg
	return c
}

func TestClientTargetsAndNoRedirect(t *testing.T) {
	token := strings.Repeat("a", 64)
	target := netip.MustParseAddrPort("192.168.42.138:9993")
	c := tlsStreamFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("credentials or URL differ")
		}
		switch r.URL.Path {
		case "/stream/targets":
			fmt.Fprintf(w, `{"targets":[%q]}`, target.String())
		case "/stream":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		default:
			t.Error("followed redirect")
		}
	})
	ctx := context.Background()
	c.UpdateToken(token, time.Now().Add(time.Minute))
	values, err := c.Targets(ctx)
	if err != nil || len(values) != 1 || values[0] != target {
		t.Fatal(values, err)
	}
	if ws, err := c.Dial(ctx, target); err == nil {
		ws.Close()
		t.Fatal("upgrade followed redirect")
	}
	for _, ep := range []string{"http://localhost/a", "https://user@example.com/a", "https://example.com/a?token=x"} {
		if NewClient(ep).endpoint != "" {
			t.Fatal("accepted unsafe server endpoint")
		}
	}
	c.UpdateToken("", time.Time{})
	if _, err := c.Targets(ctx); err == nil {
		t.Fatal("loaded targets after local revocation")
	}
}

func TestClientOriginalBytesHalfCloseAndRenew(t *testing.T) {
	old, next := strings.Repeat("1", 64), strings.Repeat("2", 64)
	target := netip.MustParseAddrPort("192.168.42.138:9993")
	payload := bytes.Repeat([]byte("z"), streamFrameSize+17)
	done := make(chan error, 1)
	c := tlsStreamFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-XT-Relay-Target") != target.String() || r.Header.Get("Authorization") != "Bearer "+old || r.URL.RawQuery != "" {
			done <- fmt.Errorf("wrong initial target/authorization")
			return
		}
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			done <- err
			return
		}
		defer ws.Close()
		ws.SetReadDeadline(time.Now().Add(4 * time.Second))
		var buf bytes.Buffer
		for _, sz := range []int{streamFrameSize, 17} {
			k, b, err := ws.ReadMessage()
			if err != nil || k != websocket.BinaryMessage || len(b) != sz {
				done <- fmt.Errorf("bad frame %d, %d, %v", k, len(b), err)
				return
			}
			buf.Write(b)
		}
		if !bytes.Equal(buf.Bytes(), payload) {
			done <- fmt.Errorf("payload changed")
			return
		}
		for _, want := range []string{"FIN", "AUTH " + next} {
			k, b, err := ws.ReadMessage()
			if err != nil || k != websocket.TextMessage || string(b) != want {
				done <- fmt.Errorf("bad control frame kind=%d size=%d err=%v", k, len(b), err)
				return
			}
		}
		if err := ws.WriteMessage(websocket.BinaryMessage, []byte("after half-close")); err != nil {
			done <- err
			return
		}
		done <- ws.WriteMessage(websocket.TextMessage, []byte("FIN"))
	})
	c.UpdateToken(old, time.Now().Add(time.Minute))
	conn, err := c.Dial(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := conn.Write(payload); err != nil || n != len(payload) {
		t.Fatal(n, err)
	}
	if err := conn.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("x")); err == nil {
		t.Fatal("write after FIN")
	}
	c.UpdateToken(next, time.Now().Add(time.Minute))
	got, err := io.ReadAll(conn)
	if err != nil || string(got) != "after half-close" {
		t.Fatal(string(got), err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestClientRejectsBadFramesAndStopsOnExpiry(t *testing.T) {
	target := netip.MustParseAddrPort("192.168.42.138:9993")
	for _, mode := range []string{"unexpected text", "oversize", "empty", "expiry", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			done := make(chan struct{})
			c := tlsStreamFixture(t, func(w http.ResponseWriter, r *http.Request) {
				up := websocket.Upgrader{}
				ws, err := up.Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer ws.Close()
				defer close(done)
				switch mode {
				case "unexpected text":
					ws.WriteMessage(websocket.TextMessage, []byte("AUTH bad"))
				case "oversize":
					ws.WriteMessage(websocket.BinaryMessage, make([]byte, streamFrameSize+1))
				case "empty":
					ws.WriteMessage(websocket.BinaryMessage, nil)
				}
				ws.SetReadDeadline(time.Now().Add(3 * time.Second))
				ws.ReadMessage()
			})
			expires := time.Now().Add(time.Minute)
			if mode == "expiry" {
				expires = time.Now().Add(700 * time.Millisecond)
			}
			c.UpdateToken(strings.Repeat("a", 64), expires)
			conn, err := c.Dial(context.Background(), target)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if mode == "revoke" {
				c.UpdateToken("", time.Time{})
			}
			conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, err := conn.Read(make([]byte, 1)); err == nil || err == io.EOF {
				t.Fatal("unexpected success or clean EOF", err)
			}
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("socket was not closed")
			}
		})
	}
}

// Use both production protocol implementations with a real TCP listener.
// Only the egress dial is mapped to localhost; the requested destination and
// every network membership/allowlist check retain the original virtual IP.
func TestClientToGatewayToTCPWithoutBoxOnTarget(t *testing.T) {
	server, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	data := bytes.Repeat([]byte("target without XTBox"), 2000)
	targetDone := make(chan error, 1)
	go func() {
		conn, err := server.Accept()
		if err != nil {
			targetDone <- err
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		payload, err := io.ReadAll(conn)
		if err == nil && !bytes.Equal(payload, data) {
			err = fmt.Errorf("target received incorrect bytes")
		}
		if err == nil {
			_, err = conn.Write([]byte("received intact"))
		}
		targetDone <- err
	}()
	network := "0011223344556677"
	target := netip.MustParseAddrPort("192.168.42.138:9993")
	token := strings.Repeat("3", 64)
	gateway, err := NewGateway(map[string]Network{network: {
		Interface: "zt-test", SourcePrefix: netip.MustParsePrefix("192.168.42.62/24"), Targets: []netip.AddrPort{target},
	}}, func(_ context.Context, bearer string, _ netip.AddrPort) (Principal, error) {
		if bearer != token {
			return Principal{}, errStreamAuth
		}
		return Principal{Network: network, Node: "1234567890", Expires: time.Now().Add(time.Minute)}, nil
	}, func(ctx context.Context, _ Network, actual netip.AddrPort) (net.Conn, error) {
		if actual != target {
			return nil, fmt.Errorf("wrong virtual destination")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp4", server.Addr().String())
	}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	c := tlsStreamFixture(t, gateway.ServeHTTP)
	c.endpoint = strings.TrimSuffix(c.endpoint, "/stream") + gatewayPath
	c.UpdateToken(token, time.Now().Add(time.Minute))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	targets, err := c.Targets(ctx)
	if err != nil || len(targets) != 1 || targets[0] != target {
		t.Fatal(targets, err)
	}
	conn, err := c.Dial(ctx, targets[0])
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if n, err := conn.Write(data); n != len(data) || err != nil {
		t.Fatal(n, err)
	}
	if err := conn.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(conn)
	if err != nil || string(response) != "received intact" {
		t.Fatal(string(response), err)
	}
	if err := <-targetDone; err != nil {
		t.Fatal(err)
	}
}
