package boxrelaystream

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	gatewayFrameBytes = 16 << 10
	maxSessions       = 64
	maxPerMember      = 4
	gatewayPath       = "/api/box/relay/stream"
)

var errAuthorizationTemporary = errors.New("relay authorization temporarily unavailable")

type Principal struct {
	Network    string    `json:"network_id"`
	Node       string    `json:"node_id"`
	Expires    time.Time `json:"-"`
	TargetNode string    `json:"target_node_id,omitempty"`
}

type Network struct {
	Interface     string           `json:"interface"`
	SourcePrefix  netip.Prefix     `json:"source_prefix"`
	Targets       []netip.AddrPort `json:"targets"`
	MemberTargets bool             `json:"member_targets"`
}

// An empty target queries the source lease. A non-empty target must also be
// authorized by the same ZeroTier network's controller.
type AuthorizeFunc func(context.Context, string, netip.AddrPort) (Principal, error)
type TargetDialFunc func(context.Context, Network, netip.AddrPort) (net.Conn, error)

type Gateway struct {
	authorize  AuthorizeFunc
	dial       TargetDialFunc
	networks   map[string]Network
	slots      chan struct{}
	authSlots  chan struct{}
	renewSlots chan struct{}
	mutex      sync.Mutex
	active     map[string]int
	attempts   map[string]dialBudget
	bandwidth  bandwidth
}

func NewGateway(networks map[string]Network, authorize AuthorizeFunc, dial TargetDialFunc, bytesPerSecond int) (*Gateway, error) {
	if authorize == nil || dial == nil || len(networks) < 1 || len(networks) > 64 || bytesPerSecond < 64<<10 || bytesPerSecond > 100<<20 {
		return nil, errors.New("invalid TCP relay gateway limits")
	}
	copied := make(map[string]Network, len(networks))
	for id, network := range networks {
		source := network.SourcePrefix.Addr()
		if !gatewayHex(id, 16) || network.Interface == "" || !isHost(network.SourcePrefix, source) || len(network.Targets) > 64 ||
			(network.MemberTargets && (len(network.Targets) != 0 || network.SourcePrefix.Bits() == 0)) ||
			(!network.MemberTargets && len(network.Targets) == 0) {
			return nil, errors.New("invalid relay network or egress interface")
		}
		initial := make(map[netip.AddrPort]bool)
		for _, target := range network.Targets {
			if target.Port() == 0 || !isHost(network.SourcePrefix, target.Addr()) || target.Addr() == source || initial[target] {
				return nil, errors.New("invalid or duplicate relay target")
			}
			initial[target] = true
		}
		network.Targets = append([]netip.AddrPort(nil), network.Targets...)
		sort.Slice(network.Targets, func(i, j int) bool { return network.Targets[i].Compare(network.Targets[j]) < 0 })
		copied[id] = network
	}
	return &Gateway{
		authorize: authorize, dial: dial, networks: copied,
		slots: make(chan struct{}, maxSessions), authSlots: make(chan struct{}, 6), renewSlots: make(chan struct{}, 2),
		active: make(map[string]int), attempts: make(map[string]dialBudget), bandwidth: bandwidth{perSecond: float64(bytesPerSecond)},
	}, nil
}

func isHost(prefix netip.Prefix, addr netip.Addr) bool {
	if !addr.Is4() || !addr.IsGlobalUnicast() || !prefix.Contains(addr) {
		return false
	}
	if prefix.Bits() >= 31 {
		return true // Both addresses are usable on an IPv4 point-to-point /31.
	}
	base := binary.BigEndian.Uint32(prefix.Masked().Addr().AsSlice())
	last := base | ^uint32(0)>>prefix.Bits()
	ip := binary.BigEndian.Uint32(addr.AsSlice())
	return ip != base && ip != last
}

func gatewayHex(s string, length int) bool {
	if len(s) != length || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (g *Gateway) verify(ctx context.Context, token string, target netip.AddrPort, renewal bool) (Principal, error) {
	if !gatewayHex(token, 64) {
		return Principal{}, errors.New("invalid bearer")
	}
	slots := g.authSlots
	if renewal {
		slots = g.renewSlots
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return Principal{}, ctx.Err()
		}
	} else {
		select {
		case slots <- struct{}{}:
		default:
			return Principal{}, errAuthorizationTemporary
		}
	}
	defer func() { <-slots }()
	call, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	p, err := g.authorize(call, token, target)
	if err != nil {
		return Principal{}, err
	}
	now := time.Now()
	if !gatewayHex(p.Network, 16) || !gatewayHex(p.Node, 10) || !p.Expires.After(now.Add(time.Second)) || p.Expires.After(now.Add(95*time.Second)) ||
		(target.IsValid() && (!gatewayHex(p.TargetNode, 10) || p.TargetNode == p.Node)) || (!target.IsValid() && p.TargetNode != "") {
		return Principal{}, errors.New("invalid relay lease")
	}
	return p, nil
}

type dialBudget struct {
	count int
	next  time.Time
}

func (g *Gateway) reserve(p Principal) func() {
	select {
	case g.slots <- struct{}{}:
	default:
		return nil
	}
	key := p.Node
	g.mutex.Lock()
	now := time.Now()
	budget := g.attempts[key]
	if !now.Before(budget.next) {
		budget = dialBudget{next: now.Add(time.Second)}
	}
	if len(g.attempts) >= 512 {
		for node, entry := range g.attempts {
			if !now.Before(entry.next) {
				delete(g.attempts, node)
			}
		}
	}
	if g.active[key] >= maxPerMember || budget.count >= 4 || len(g.attempts) >= 512 {
		g.mutex.Unlock()
		<-g.slots
		return nil
	}
	g.active[key]++
	budget.count++
	g.attempts[key] = budget
	g.mutex.Unlock()
	return func() {
		g.mutex.Lock()
		g.active[key]--
		if g.active[key] == 0 {
			delete(g.active, key)
		}
		g.mutex.Unlock()
		<-g.slots
	}
}

var gatewayUpgrade = websocket.Upgrader{
	HandshakeTimeout: 5 * time.Second,
	ReadBufferSize:   4096,
	WriteBufferSize:  4096,
	CheckOrigin:      func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet || r.ContentLength != 0 || r.URL.RawQuery != "" || r.Header.Get("Origin") != "" ||
		(r.URL.Path != gatewayPath && r.URL.Path != gatewayPath+"/targets") {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == gatewayPath && !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "websocket required", http.StatusUpgradeRequired)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	p, err := g.verify(r.Context(), token, netip.AddrPort{}, false)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	network, ok := g.networks[p.Network]
	if r.URL.Path == gatewayPath+"/targets" {
		targets := network.Targets
		if len(targets) == 0 {
			targets = []netip.AddrPort{}
		}
		var prefix string
		if network.MemberTargets {
			prefix = network.SourcePrefix.Masked().String()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Targets      []netip.AddrPort `json:"targets"`
			MemberPrefix string           `json:"member_prefix,omitempty"`
		}{targets, prefix})
		return
	}
	target, err := netip.ParseAddrPort(r.Header.Get("X-XT-Relay-Target"))
	if !ok || err != nil || !allowedTarget(network, target) {
		http.Error(w, "target not authorized", http.StatusForbidden)
		return
	}
	release := g.reserve(p)
	if release == nil {
		http.Error(w, "relay capacity", http.StatusTooManyRequests)
		return
	}
	defer release()
	var checkedTarget netip.AddrPort
	if network.MemberTargets {
		checkedTarget = target
		qualified, err := g.verify(r.Context(), token, checkedTarget, false)
		if err != nil || qualified.Network != p.Network || qualified.Node != p.Node {
			http.Error(w, "target not authorized", http.StatusForbidden)
			return
		}
		p.Expires = minTime(p.Expires, qualified.Expires)
		p.TargetNode = qualified.TargetNode
	}
	ctx, cancel := context.WithDeadline(r.Context(), minTime(time.Now().Add(5*time.Second), p.Expires))
	peer, err := g.dial(ctx, network, target)
	cancel()
	if err != nil || !p.Expires.After(time.Now()) {
		if peer != nil {
			_ = peer.Close()
		}
		http.Error(w, "target unreachable", http.StatusBadGateway)
		return
	}
	defer peer.Close()
	ws, err := gatewayUpgrade.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	g.forward(r.Context(), ws, peer, p, checkedTarget)
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func allowedTarget(network Network, target netip.AddrPort) bool {
	if network.MemberTargets {
		return target.Port() != 0 && target.Addr() != network.SourcePrefix.Addr() && isHost(network.SourcePrefix, target.Addr())
	}
	for _, allowed := range network.Targets {
		if allowed == target {
			return true
		}
	}
	return false
}

func (g *Gateway) forward(parent context.Context, ws *websocket.Conn, target net.Conn, initial Principal, qualified netip.AddrPort) {
	defer ws.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	ws.SetReadLimit(gatewayFrameBytes)
	expires := initial.Expires
	var leaseMu sync.Mutex
	leaseChanged := make(chan struct{}, 1)
	expiration := func() time.Time {
		leaseMu.Lock()
		defer leaseMu.Unlock()
		return expires
	}

	upstream := make(chan error, 1)
	go func() {
		upstream <- g.copyToTarget(ctx, ws, target, initial, qualified, &leaseMu, &expires, leaseChanged)
	}()
	downstream := make(chan error, 1)
	go func() {
		downstream <- g.copyFromTarget(ctx, ws, target)
	}()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	leaseDeadline := time.NewTimer(time.Until(initial.Expires))
	defer leaseDeadline.Stop()
	for upstream != nil || downstream != nil {
		select {
		case <-ctx.Done():
			_ = target.Close()
			_ = ws.Close()
			return
		case err := <-upstream:
			upstream = nil
			if err != nil {
				_ = target.Close()
				return
			}
		case err := <-downstream:
			downstream = nil
			if err != nil {
				_ = target.Close()
				return
			}
		case <-leaseDeadline.C:
			next := time.Until(expiration())
			if next <= 0 {
				_ = target.Close()
				return
			}
			leaseDeadline.Reset(next)
		case <-leaseChanged:
			leaseDeadline.Reset(max(0, time.Until(expiration())))
		case <-ping.C:
			if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(3*time.Second)) != nil {
				_ = target.Close()
				return
			}
		}
	}
}

func (g *Gateway) copyToTarget(ctx context.Context, ws *websocket.Conn, target net.Conn, initial Principal, qualified netip.AddrPort, leaseMu *sync.Mutex, expires *time.Time, leaseChanged chan<- struct{}) error {
	var lastAuth time.Time
	ended := false
	for {
		kind, message, err := ws.ReadMessage()
		if err != nil {
			return err
		}
		switch kind {
		case websocket.BinaryMessage:
			if ended || len(message) == 0 {
				return errors.New("invalid client relay frame")
			}
			if err := g.bandwidth.wait(ctx, len(message)); err != nil {
				return err
			}
			_ = target.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := io.Copy(target, bytes.NewReader(message)); err != nil {
				return err
			}
		case websocket.TextMessage:
			if string(message) == "FIN" && !ended {
				closer, ok := target.(interface{ CloseWrite() error })
				if !ok {
					return errors.New("target does not support half-close")
				}
				if err := closer.CloseWrite(); err != nil {
					return err
				}
				ended = true
				continue // the client can still update its lease while receiving
			}
			token, ok := strings.CutPrefix(string(message), "AUTH ")
			if !ok || time.Since(lastAuth) < 5*time.Second {
				return errors.New("invalid lease update")
			}
			lastAuth = time.Now()
			leaseMu.Lock()
			current := *expires
			leaseMu.Unlock()
			// Reserve capacity for established streams and wait only within the
			// old lease if other streams are renewing at the same instant.
			call, cancel := context.WithDeadline(ctx, current)
			fresh, err := g.renewAuthorization(call, token, qualified)
			cancel()
			if err != nil || fresh.Network != initial.Network || fresh.Node != initial.Node || fresh.TargetNode != initial.TargetNode {
				return errors.New("unauthorized lease update")
			}
			leaseMu.Lock()
			*expires = fresh.Expires
			leaseMu.Unlock()
			select {
			case leaseChanged <- struct{}{}:
			default:
			}
		default:
			return errors.New("unsupported client relay frame")
		}
	}
}

func (g *Gateway) renewAuthorization(ctx context.Context, token string, target netip.AddrPort) (Principal, error) {
	for delay := 500 * time.Millisecond; ; delay = min(5*time.Second, 2*delay) {
		fresh, err := g.verify(ctx, token, target, true)
		if !errors.Is(err, errAuthorizationTemporary) {
			return fresh, err
		}
		jitter := time.Duration(rand.IntN(int(delay / 2)))
		timer := time.NewTimer(delay + jitter)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Principal{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (g *Gateway) copyFromTarget(ctx context.Context, ws *websocket.Conn, target net.Conn) error {
	buf := make([]byte, gatewayFrameBytes)
	for {
		n, err := target.Read(buf)
		if n > 0 {
			if wait := g.bandwidth.wait(ctx, n); wait != nil {
				return wait
			}
			_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if write := ws.WriteMessage(websocket.BinaryMessage, buf[:n]); write != nil {
				return write
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
				return ws.WriteMessage(websocket.TextMessage, []byte("FIN"))
			}
			return err
		}
	}
}

// Share a bounded byte budget across both directions of every relay stream.
type bandwidth struct {
	mu        sync.Mutex
	last      time.Time
	available float64
	perSecond float64
}

func (b *bandwidth) wait(ctx context.Context, n int) error {
	for {
		b.mu.Lock()
		now := time.Now()
		b.available = min(b.perSecond/4, b.available+now.Sub(b.last).Seconds()*b.perSecond)
		b.last = now
		if b.available >= float64(n) {
			b.available -= float64(n)
			b.mu.Unlock()
			return nil
		}
		b.mu.Unlock()
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// LoopbackAuthorizer delegates only the short authentication request to PHP.
func LoopbackAuthorizer(address string) (AuthorizeFunc, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/box/relay/stream-authorize" {
		return nil, errors.New("relay authorizer must be the fixed loopback PHP endpoint")
	}
	client := &http.Client{Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: 25 * time.Second},
	}
	return func(ctx context.Context, bearer string, target netip.AddrPort) (Principal, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
		if err != nil {
			return Principal{}, err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		if target.IsValid() {
			req.Header.Set("X-XT-Relay-Target", target.String())
		}
		resp, err := client.Do(req)
		if err != nil {
			return Principal{}, errAuthorizationTemporary
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			return Principal{}, errAuthorizationTemporary
		}
		if resp.StatusCode != http.StatusOK {
			return Principal{}, errors.New("relay authorization denied")
		}
		var result struct {
			Principal
			ExpiresAt int64  `json:"expires_at"`
			Target    string `json:"target"`
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 513))
		if err != nil || len(data) > 512 || json.Unmarshal(data, &result) != nil {
			return Principal{}, errors.New("invalid relay authorization response")
		}
		if (target.IsValid() && result.Target != target.String()) || (!target.IsValid() && result.Target != "") {
			return Principal{}, errors.New("relay authorization did not bind the exact target")
		}
		result.Expires = time.Unix(result.ExpiresAt, 0)
		return result.Principal, nil
	}, nil
}
