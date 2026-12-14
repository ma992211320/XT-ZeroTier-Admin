package pmclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const storageHeartbeat = 2 * time.Second

type hotStorageRoute struct {
	host      string
	transport *http.Transport
	health    atomic.Pointer[storageRouteHealth]
}

type storageRouteHealth struct{ installID string }

type hotStorageRoutes struct {
	client  *Client
	probeMu sync.Mutex
	cancel  context.CancelFunc
	ready   chan struct{}
	routes  []*hotStorageRoute
	active  atomic.Pointer[hotStorageRoute]
}

func (s *storageSession) stopHotRoutesLocked() {
	if s.hot != nil {
		s.hot.cancel()
		s.hot.closeIdle()
		s.hot = nil
	}
}

func (h *hotStorageRoutes) closeIdle() {
	for _, route := range h.routes {
		route.transport.CloseIdleConnections()
	}
}

func (c *Client) hotRoutes() *hotStorageRoutes {
	s := c.session
	s.routeMu.Lock()
	defer s.routeMu.Unlock()
	if len(s.backupHosts) == 0 || s.ctx.Err() != nil {
		return nil
	}
	if s.hot != nil {
		return s.hot
	}
	ctx, cancel := context.WithCancel(s.ctx)
	hot := &hotStorageRoutes{client: c, cancel: cancel, ready: make(chan struct{})}
	port := strconv.Itoa(c.cfg.Port)
	for _, host := range append([]string{c.cfg.Host}, s.backupHosts...) {
		address := net.JoinHostPort(host, port)
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		transport.MaxIdleConnsPerHost = 1
		dialer := &net.Dialer{Timeout: alternateDialWait, KeepAlive: 30 * time.Second}
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, alternateDialWait)
			defer cancel()
			return c.dialStorage(ctx, dialer, network, address, "zt", probeFromContext(ctx))
		}
		hot.routes = append(hot.routes, &hotStorageRoute{host: host, transport: transport})
	}
	s.hot = hot
	go hot.maintain(ctx)
	return hot
}

func (h *hotStorageRoutes) maintain(ctx context.Context) {
	defer h.closeIdle()
	h.check(ctx)
	close(h.ready)
	ticker := time.NewTicker(storageHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.check(ctx)
		}
	}
}

func (h *hotStorageRoutes) check(ctx context.Context) {
	h.probeMu.Lock()
	defer h.probeMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	c := h.client
	var probes sync.WaitGroup
	for _, route := range h.routes {
		probes.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, alternateDialWait)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL()+"/api/hello", nil)
			if err == nil {
				resp, err := route.transport.RoundTrip(req)
				if err == nil {
					hello, readErr := readStorageHello(resp)
					_ = resp.Body.Close()
					if readErr == nil && hello.InstallID != "" {
						route.health.Store(&storageRouteHealth{installID: hello.InstallID})
						return
					}
				}
			}
			route.invalidate()
		})
	}
	probes.Wait()
}

func (r *hotStorageRoute) invalidate() {
	r.health.Store(nil)
	r.transport.CloseIdleConnections()
}

func (h *hotStorageRoutes) matchingRoutes(active *hotStorageRoute) []*hotStorageRoute {
	c := h.client
	c.cfgMu.Lock()
	expected := c.cfg.InstallID
	c.cfgMu.Unlock()
	usable := make([]*hotStorageRoute, 0, len(h.routes))
	for _, route := range h.routes {
		health := route.health.Load()
		if health != nil && (expected == "" || health.installID == expected) {
			usable = append(usable, route)
			if route == active {
				copy(usable[1:], usable[:len(usable)-1])
				usable[0] = active
			}
		}
	}
	return usable
}

func (h *hotStorageRoutes) RoundTrip(req *http.Request) (*http.Response, error) {
	select {
	case <-h.ready:
	case <-req.Context().Done():
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, req.Context().Err()
	}

	previous := h.active.Load()
	ordered := h.matchingRoutes(previous)
	if len(ordered) == 0 {
		h.check(req.Context())
		previous = h.active.Load()
		ordered = h.matchingRoutes(previous)
	}
	if len(ordered) == 0 {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("连不上储存端：没有可用的已验证线路")
	}
	var lastErr error
	// Registration upserts the same device and token, including while approval
	// is pending. Retrying it cannot create another approval record.
	registration := req.Method == http.MethodPost && req.URL.Path == "/api/register"
	hello := req.Method == http.MethodGet && req.URL.Path == "/api/hello"
	repeatable := req.Method == http.MethodGet || req.Method == http.MethodHead || registration
	for i, route := range ordered {
		var gotConnection atomic.Bool
		ctx := httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			GotConn: func(httptrace.GotConnInfo) { gotConnection.Store(true) },
		})
		cancel := func() {}
		if i < len(ordered)-1 && (registration || hello) {
			ctx, cancel = context.WithTimeout(ctx, alternateDialWait)
		}
		attempt := req.Clone(ctx)
		if i > 0 && req.Body != nil && req.Body != http.NoBody {
			attempt.Body, lastErr = req.GetBody()
			if lastErr != nil {
				cancel()
				return nil, lastErr
			}
		}
		resp, err := route.transport.RoundTrip(attempt)
		if err == nil {
			h.active.CompareAndSwap(previous, route)
			resp.Body = &sessionResponseBody{ReadCloser: resp.Body, release: cancel}
			return resp, nil
		}
		cancel()
		lastErr = err
		route.invalidate()
		// Never repeat a mutation after the transport had a connection. For
		// streaming bodies even a pre-write failure is left to the caller.
		if req.Context().Err() != nil ||
			(gotConnection.Load() && !repeatable) ||
			(req.Body != nil && req.Body != http.NoBody && req.GetBody == nil) {
			break
		}
	}
	return nil, lastErr
}
