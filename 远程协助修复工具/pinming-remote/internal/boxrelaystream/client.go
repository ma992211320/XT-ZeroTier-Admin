package boxrelaystream

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const DefaultEndpoint = "https://zero.kj1001.top/api/box/relay/stream"
const streamFrameSize = 16 << 10

var errStreamAuth = errors.New("server relay authorization unavailable")
var errStreamProtocol = errors.New("invalid server relay stream")

type streamCredentials struct {
	token   string
	expires time.Time
	epoch   uint64
	changed chan struct{}
}

// Client holds the short-lived membership of exactly one local network.
type Client struct {
	endpoint string
	http     *http.Client
	ws       *websocket.Dialer
	mu       sync.Mutex
	creds    streamCredentials
}

func NewClient(endpoint string) *Client {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		endpoint = ""
	} else {
		endpoint = strings.TrimRight(u.String(), "/")
	}
	secure := &tls.Config{MinVersion: tls.VersionTLS12}
	return &Client{endpoint: endpoint,
		http: &http.Client{Transport: &http.Transport{TLSClientConfig: secure, DisableKeepAlives: true}, Timeout: 8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		ws:    &websocket.Dialer{TLSClientConfig: secure, HandshakeTimeout: 8 * time.Second},
		creds: streamCredentials{changed: make(chan struct{})}}
}

func validStreamToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	for _, c := range []byte(token) {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func (c *Client) UpdateToken(token string, expires time.Time) {
	now := time.Now()
	if !validStreamToken(token) || !now.Before(expires) {
		token, expires = "", time.Time{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.creds
	if token == old.token && expires.Equal(old.expires) {
		return
	}
	epoch := old.epoch
	if token == "" || !now.Before(old.expires) {
		epoch++
	}
	c.creds = streamCredentials{token, expires, epoch, make(chan struct{})}
	close(old.changed)
}

func (c *Client) credentials() streamCredentials {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.creds
}

func validStreamTarget(target netip.AddrPort) bool {
	return target.Port() != 0 && target.Addr().Is4() && target.Addr().IsGlobalUnicast()
}

type TargetScope struct {
	Targets []netip.AddrPort
	Prefix  netip.Prefix
}

func (c *Client) Targets(ctx context.Context) ([]netip.AddrPort, error) {
	scope, err := c.Scope(ctx)
	return scope.Targets, err
}

func (c *Client) Scope(ctx context.Context) (TargetScope, error) {
	s := c.credentials()
	if c.endpoint == "" || s.token == "" || !time.Now().Before(s.expires) {
		return TargetScope{}, errStreamAuth
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"/targets", nil)
	if err != nil {
		return TargetScope{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := c.http.Do(req)
	if err != nil {
		return TargetScope{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return TargetScope{}, errors.New("server relay target list unavailable")
	}
	const max = 32 << 10
	body, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(body) > max {
		return TargetScope{}, errStreamProtocol
	}
	var result struct {
		Targets      []string `json:"targets"`
		MemberPrefix string   `json:"member_prefix"`
	}
	if json.Unmarshal(body, &result) != nil || result.Targets == nil || len(result.Targets) > 256 {
		return TargetScope{}, errStreamProtocol
	}
	var scope TargetScope
	if result.MemberPrefix != "" {
		prefix, err := netip.ParsePrefix(result.MemberPrefix)
		if err != nil || !prefix.Addr().Is4() || prefix.Bits() == 0 || prefix != prefix.Masked() || len(result.Targets) != 0 {
			return TargetScope{}, errStreamProtocol
		}
		scope.Prefix = prefix
	}
	addrs := make([]netip.AddrPort, 0, len(result.Targets))
	seen := make(map[netip.AddrPort]bool)
	for _, item := range result.Targets {
		ap, err := netip.ParseAddrPort(item)
		if err != nil || !validStreamTarget(ap) || seen[ap] {
			return TargetScope{}, errStreamProtocol
		}
		seen[ap] = true
		addrs = append(addrs, ap)
	}
	now := c.credentials()
	if now.epoch != s.epoch || now.token == "" || !time.Now().Before(now.expires) {
		return TargetScope{}, errStreamAuth
	}
	scope.Targets = addrs
	return scope, nil
}

func (c *Client) Dial(ctx context.Context, target netip.AddrPort) (net.Conn, error) {
	s := c.credentials()
	if c.endpoint == "" || s.token == "" || !time.Now().Before(s.expires) {
		return nil, errStreamAuth
	}
	if !validStreamTarget(target) {
		return nil, errors.New("invalid server relay destination")
	}
	header := http.Header{}
	header.Set("Authorization", "Bearer "+s.token)
	header.Set("X-XT-Relay-Target", target.String())
	// The gorilla dialer returns non-101 responses directly, including redirects.
	ws, res, err := c.ws.DialContext(ctx, "wss"+strings.TrimPrefix(c.endpoint, "https"), header)
	if err != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		return nil, err
	}
	current := c.credentials()
	if current.epoch != s.epoch || current.token == "" || !time.Now().Before(current.expires) || ctx.Err() != nil {
		ws.Close()
		return nil, errStreamAuth
	}
	r, w := net.Pipe()
	conn := &clientStream{ws: ws, reader: r, feed: w, done: make(chan struct{})}
	ws.SetReadLimit(streamFrameSize)
	go conn.readFrames()
	go c.renew(conn, s)
	return conn, nil
}

func (c *Client) renew(conn *clientStream, sent streamCredentials) {
	var nextAuth time.Time
	for {
		now := c.credentials()
		if now.epoch != sent.epoch || now.token == "" || !time.Now().Before(now.expires) {
			conn.finish(errStreamAuth)
			return
		}
		if now.token != sent.token {
			if !time.Now().Before(sent.expires) {
				conn.finish(errStreamAuth)
				return
			}
			if wait := time.Until(nextAuth); wait > 0 {
				timer := time.NewTimer(min(wait, time.Until(sent.expires)))
				select {
				case <-conn.done:
					timer.Stop()
					return
				case <-now.changed:
				case <-timer.C:
				}
				timer.Stop()
				continue
			}
			// Allow a blocked application write only until the old authorization expires.
			limit := time.AfterFunc(min(time.Until(sent.expires), 5*time.Second), func() { conn.finish(errStreamAuth) })
			err := conn.writeAuth(now.token)
			limit.Stop()
			nextAuth = time.Now().Add(5100 * time.Millisecond)
			if err != nil {
				conn.finish(err)
				return
			}
		}
		sent = now
		timer := time.NewTimer(time.Until(now.expires))
		select {
		case <-conn.done:
			timer.Stop()
			return
		case <-now.changed:
		case <-timer.C:
		}
		timer.Stop()
	}
}

type clientStream struct {
	ws            *websocket.Conn
	reader, feed  net.Conn
	done          chan struct{}
	once          sync.Once
	mu            sync.Mutex // terminal error and remote half-close
	failure       error
	remoteFin     bool
	writer        sync.Mutex // one gorilla message writer, including FIN/AUTH
	localFin      bool
	deadlines     sync.Mutex
	writeDeadline time.Time
}

func (s *clientStream) finish(err error) {
	s.once.Do(func() {
		s.mu.Lock()
		s.failure = err
		s.mu.Unlock()
		close(s.done)
		s.ws.Close()
		s.feed.Close()
	})
}

func (s *clientStream) readFrames() {
	for {
		kind, msg, err := s.ws.ReadMessage()
		if err != nil {
			s.finish(err)
			return
		}
		s.mu.Lock()
		fin := s.remoteFin
		if !fin && kind == websocket.TextMessage && bytes.Equal(msg, []byte("FIN")) {
			s.remoteFin = true
		}
		s.mu.Unlock()
		switch {
		case fin:
			s.finish(errStreamProtocol)
			return
		case kind == websocket.BinaryMessage && len(msg) > 0 && len(msg) <= streamFrameSize:
			if _, err = s.feed.Write(msg); err != nil {
				s.finish(err)
				return
			}
		case kind == websocket.TextMessage && bytes.Equal(msg, []byte("FIN")):
			s.feed.Close()
		default:
			s.finish(errStreamProtocol)
			return
		}
	}
}

func (s *clientStream) Read(p []byte) (int, error) {
	n, err := s.reader.Read(p)
	if err == io.EOF {
		s.mu.Lock()
		if s.failure != nil && !s.remoteFin {
			err = s.failure
		}
		s.mu.Unlock()
	}
	return n, err
}

func (s *clientStream) frame(kind int, p []byte) error {
	s.deadlines.Lock()
	deadline := time.Now().Add(10 * time.Second)
	if !s.writeDeadline.IsZero() && s.writeDeadline.Before(deadline) {
		deadline = s.writeDeadline
	}
	s.ws.SetWriteDeadline(deadline)
	s.deadlines.Unlock()
	if err := s.ws.WriteMessage(kind, p); err != nil {
		s.finish(err)
		return err
	}
	return nil
}
func (s *clientStream) writeAuth(token string) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	return s.frame(websocket.TextMessage, []byte("AUTH "+token))
}
func (s *clientStream) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n := min(len(p), streamFrameSize)
		s.writer.Lock()
		if s.localFin {
			s.writer.Unlock()
			return total, net.ErrClosed
		}
		err := s.frame(websocket.BinaryMessage, p[:n])
		s.writer.Unlock()
		if err != nil {
			return total, err
		}
		total += n
		p = p[n:]
	}
	return total, nil
}

func (s *clientStream) CloseWrite() error {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.localFin {
		return nil
	}
	s.localFin = true
	return s.frame(websocket.TextMessage, []byte("FIN"))
}

func (s *clientStream) Close() error                      { s.finish(net.ErrClosed); return nil }
func (s *clientStream) LocalAddr() net.Addr               { return s.ws.LocalAddr() }
func (s *clientStream) RemoteAddr() net.Addr              { return s.ws.RemoteAddr() }
func (s *clientStream) SetReadDeadline(t time.Time) error { return s.reader.SetReadDeadline(t) }
func (s *clientStream) SetWriteDeadline(t time.Time) error {
	s.deadlines.Lock()
	defer s.deadlines.Unlock()
	s.writeDeadline = t
	return s.ws.UnderlyingConn().SetWriteDeadline(t)
}
func (s *clientStream) SetDeadline(t time.Time) error {
	return errors.Join(s.SetReadDeadline(t), s.SetWriteDeadline(t))
}
