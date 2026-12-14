package boxrelaystream

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestGatewayRejectsNonHostTargets(t *testing.T) {
	auth := func(context.Context, string, netip.AddrPort) (Principal, error) { return Principal{}, nil }
	dial := func(context.Context, Network, netip.AddrPort) (net.Conn, error) { return nil, nil }
	for _, destination := range []string{"192.168.42.0:9993", "192.168.42.255:9993", "192.168.42.62:9993", "192.168.193.138:9993"} {
		network := Network{Interface: "zt-test", SourcePrefix: netip.MustParsePrefix("192.168.42.62/24"), Targets: []netip.AddrPort{netip.MustParseAddrPort(destination)}}
		if _, err := NewGateway(map[string]Network{"1234567890abcdef": network}, auth, dial, 1<<20); err == nil {
			t.Errorf("gateway accepted invalid target %s", destination)
		}
	}
}

func TestGatewayDialsOnlyAuthorizedTargetAndCopiesItsTCPStream(t *testing.T) {
	leaf, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer leaf.Close()
	leafResult := make(chan error, 1)
	go func() {
		c, err := leaf.Accept()
		if err != nil {
			leafResult <- err
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		input, err := io.ReadAll(c)
		if err == nil {
			_, err = fmt.Fprintf(c, "B received %s", input)
		}
		leafResult <- err
	}()

	const network = "1234567890abcdef"
	token := strings.Repeat("1", 64)
	otherToken := strings.Repeat("2", 64)
	target := netip.MustParseAddrPort("192.168.42.138:9993")
	source := netip.MustParsePrefix("192.168.42.62/24")
	var dials atomic.Int32
	g, err := NewGateway(map[string]Network{network: {Interface: "zt-test", SourcePrefix: source, Targets: []netip.AddrPort{target}}},
		func(ctx context.Context, bearer string, _ netip.AddrPort) (Principal, error) {
			if bearer == token {
				return Principal{Network: network, Node: "1111111111", Expires: time.Now().Add(time.Minute)}, nil
			}
			if bearer == otherToken {
				return Principal{Network: "abcdef1234567890", Node: "2222222222", Expires: time.Now().Add(time.Minute)}, nil
			}
			return Principal{}, fmt.Errorf("denied")
		},
		func(ctx context.Context, n Network, want netip.AddrPort) (net.Conn, error) {
			dials.Add(1)
			if n.Interface != "zt-test" || n.SourcePrefix != source || target != want {
				return nil, fmt.Errorf("incorrect egress route")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", leaf.Addr().String())
		}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(g)
	defer server.Close()
	dial := func(tkn, addr string) (*websocket.Conn, int) {
		t.Helper()
		header := http.Header{"Authorization": {"Bearer " + tkn}, "X-XT-Relay-Target": {addr}}
		c, res, _ := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+gatewayPath, header)
		if res == nil {
			t.Fatal("no gateway response")
		}
		if res.Body != nil {
			res.Body.Close()
		}
		return c, res.StatusCode
	}
	for _, row := range []struct {
		bearer, target string
		expect         int
	}{
		{"not-a-token", target.String(), http.StatusUnauthorized},
		{otherToken, target.String(), http.StatusForbidden},
		{token, "192.168.42.138:22", http.StatusForbidden},
		{token, "127.0.0.1:9993", http.StatusForbidden},
	} {
		if c, code := dial(row.bearer, row.target); c != nil || code != row.expect {
			t.Fatalf("unexpected response %d, wanted %d", code, row.expect)
		}
	}
	if dials.Load() != 0 {
		t.Fatal("disallowed destinations were dialed")
	}
	for _, identity := range []struct {
		bearer string
		count  int
	}{{token, 1}, {otherToken, 0}} {
		req, _ := http.NewRequest(http.MethodGet, server.URL+gatewayPath+"/targets", nil)
		req.Header.Set("Authorization", "Bearer "+identity.bearer)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var directory struct {
			Targets []netip.AddrPort `json:"targets"`
		}
		err = json.NewDecoder(resp.Body).Decode(&directory)
		resp.Body.Close()
		if err != nil || len(directory.Targets) != identity.count ||
			(identity.count != 0 && directory.Targets[0] != target) {
			t.Fatalf("incorrect target directory: %v / %v", directory.Targets, err)
		}
	}
	c, code := dial(token, target.String())
	if c == nil || code != http.StatusSwitchingProtocols {
		t.Fatalf("failed to open authorized stream: HTTP %d", code)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := c.WriteMessage(websocket.BinaryMessage, []byte("original IP connection")); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteMessage(websocket.TextMessage, []byte("FIN")); err != nil {
		t.Fatal(err)
	}
	messageType, body, err := c.ReadMessage()
	if err != nil || messageType != websocket.BinaryMessage || string(body) != "B received original IP connection" {
		t.Fatalf("invalid data from B: %d, %q, %v", messageType, body, err)
	}
	messageType, body, err = c.ReadMessage()
	if err != nil || messageType != websocket.TextMessage || string(body) != "FIN" {
		t.Fatalf("FIN was not propagated: %v", err)
	}
	if err := <-leafResult; err != nil {
		t.Fatal(err)
	}
}

func TestMemberScopeDialsObservedPortAndRechecksDestinationOnRenewal(t *testing.T) {
	const network = "1234567890abcdef"
	source := netip.MustParsePrefix("192.168.42.62/24")
	target := netip.MustParseAddrPort("192.168.42.138:8888")
	var reassigned atomic.Bool
	var temporaryRetry atomic.Int32
	var dials atomic.Int32
	leaf, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer leaf.Close()
	go func() {
		c, err := leaf.Accept()
		if err == nil {
			defer c.Close()
			_, _ = io.Copy(c, c)
		}
	}()
	auth := func(_ context.Context, bearer string, want netip.AddrPort) (Principal, error) {
		p := Principal{Network: network, Node: "1111111111", Expires: time.Now().Add(time.Minute)}
		if !want.IsValid() {
			return p, nil
		}
		if want != target {
			return Principal{}, fmt.Errorf("no current member at destination")
		}
		if bearer == strings.Repeat("b", 64) && temporaryRetry.Add(1) == 1 {
			return Principal{}, errAuthorizationTemporary
		}
		p.TargetNode = "2222222222"
		if reassigned.Load() {
			p.TargetNode = "3333333333"
		}
		return p, nil
	}
	gateway, err := NewGateway(map[string]Network{network: {Interface: "zt-test", SourcePrefix: source, MemberTargets: true}}, auth,
		func(ctx context.Context, _ Network, want netip.AddrPort) (net.Conn, error) {
			dials.Add(1)
			if want != target {
				return nil, fmt.Errorf("incorrect destination")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", leaf.Addr().String())
		}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(gateway)
	defer server.Close()
	client := NewClient(server.URL + gatewayPath)
	client.http = server.Client()
	token := strings.Repeat("a", 64)
	client.UpdateToken(token, time.Now().Add(time.Minute))
	scope, err := client.Scope(t.Context())
	if err != nil || scope.Prefix != source.Masked() || len(scope.Targets) != 0 {
		t.Fatalf("incorrect member scope: %v / %v", scope, err)
	}
	wsDialer := websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig}
	dial := func(want string) (*websocket.Conn, int) {
		t.Helper()
		header := http.Header{"Authorization": {"Bearer " + token}, "X-XT-Relay-Target": {want}}
		c, res, err := wsDialer.Dial("wss"+strings.TrimPrefix(server.URL, "https")+gatewayPath, header)
		if res == nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return c, res.StatusCode
	}
	for _, wrong := range []string{"192.168.42.62:8888", "192.168.42.180:8888", "192.168.193.138:8888"} {
		if c, code := dial(wrong); c != nil || code != http.StatusForbidden {
			t.Fatalf("unexpected authorization for %s: %d", wrong, code)
		}
	}
	if dials.Load() != 0 {
		t.Fatal("unauthorized host was dialed")
	}
	c, code := dial(target.String())
	if c == nil || code != http.StatusSwitchingProtocols {
		t.Fatalf("authorized non-default TCP port returned %d", code)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := c.WriteMessage(websocket.BinaryMessage, []byte("health")); err != nil {
		t.Fatal(err)
	}
	if _, payload, err := c.ReadMessage(); err != nil || string(payload) != "health" {
		t.Fatalf("no business response: %q / %v", payload, err)
	}
	if err := c.WriteMessage(websocket.TextMessage, []byte("AUTH "+strings.Repeat("b", 64))); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteMessage(websocket.BinaryMessage, []byte("after renewal")); err != nil {
		t.Fatal(err)
	}
	if _, payload, err := c.ReadMessage(); err != nil || string(payload) != "after renewal" || temporaryRetry.Load() != 2 {
		t.Fatalf("temporary authorization failure interrupted a valid flow: %q / %v", payload, err)
	}
	// A client sends renewal frames at least five seconds apart.
	time.Sleep(5 * time.Second)
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	reassigned.Store(true)
	if err := c.WriteMessage(websocket.TextMessage, []byte("AUTH "+strings.Repeat("c", 64))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ReadMessage(); err == nil {
		t.Fatal("old stream survived reassignment of its destination to another member")
	}
}
