package pmclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptrace"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type connectionProbeKey struct{}

type probeEvent struct {
	Stage     string `json:"stage"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Route     string `json:"route,omitempty"`
	Address   string `json:"address,omitempty"`
	Cause     string `json:"cause,omitempty"`
	Reused    bool   `json:"reused,omitempty"`
}

type probeFailure struct {
	Stage string `json:"stage"`
	Cause string `json:"cause"`
}

// ConnectionProbeReport contains only timing and safe connection metadata.
type ConnectionProbeReport struct {
	ElapsedMS  int64         `json:"elapsed_ms"`
	Route      string        `json:"route"`
	Target     string        `json:"target"`
	Events     []probeEvent  `json:"events"`
	HTTPStatus int           `json:"http_status,omitempty"`
	Failure    *probeFailure `json:"failure,omitempty"`
}

// ConnectionProbe records one request, including fallback and reused connections.
type ConnectionProbe struct {
	mu        sync.Mutex
	start     time.Time
	lan       string
	peer      string
	peerRoute string
	report    ConnectionProbeReport
}

// TraceConnectionProbe enables diagnostics for the request made with the returned context.
func (c *Client) TraceConnectionProbe(ctx context.Context) (context.Context, *ConnectionProbe) {
	mode, host := c.Route()
	c.cfgMu.Lock()
	port := strconv.Itoa(c.cfg.Port)
	target := net.JoinHostPort(c.cfg.Host, port)
	c.cfgMu.Unlock()
	p := &ConnectionProbe{start: time.Now()}
	p.report.Route = mode
	p.report.Target = safeProbeAddress(target)
	if mode == "lan" {
		p.lan = safeProbeAddress(net.JoinHostPort(host, port))
	}
	ctx = context.WithValue(ctx, connectionProbeKey{}, p)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			address := safeProbeAddress(info.Conn.RemoteAddr().String())
			route := "unknown"
			p.mu.Lock()
			switch {
			case address == p.lan && address != "":
				route = "lan"
			case address == p.report.Target && address != "":
				route = "zt"
			case address == p.peer && address != "":
				route = p.peerRoute
			}
			p.mu.Unlock()
			p.add(probeEvent{Stage: "connection", Route: route, Address: address, Reused: info.Reused})
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			p.add(probeEvent{Stage: "write_request", Cause: safeProbeError(info.Err)})
		},
		GotFirstResponseByte: func() { p.add(probeEvent{Stage: "first_byte"}) },
	}), p
}

func probeFromContext(ctx context.Context) *ConnectionProbe {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(connectionProbeKey{}).(*ConnectionProbe)
	return p
}

func (p *ConnectionProbe) add(event probeEvent) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	event.ElapsedMS = time.Since(p.start).Milliseconds()
	if len(p.report.Events) < 16 {
		p.report.Events = append(p.report.Events, event)
	}
	if event.Stage == "dial_done" && event.Cause == "" {
		p.peer, p.peerRoute = event.Address, event.Route
		if event.Route == "lan" {
			p.lan = event.Address
		}
	}
}

func (p *ConnectionProbe) response(code int) {
	if p != nil {
		p.mu.Lock()
		p.report.HTTPStatus = code
		p.mu.Unlock()
	}
}

func (p *ConnectionProbe) fail(stage, cause string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if stage == "transport" {
		stage = "connect"
		for _, event := range p.report.Events {
			switch {
			case event.Stage == "connection":
				stage = "write_request"
			case event.Stage == "write_request" && event.Cause == "":
				stage = "wait_for_response"
			case event.Stage == "first_byte":
				stage = "read_response_headers"
			}
		}
	}
	p.report.Failure = &probeFailure{Stage: stage, Cause: cause}
}

// Report takes a snapshot because transport callbacks can still be finishing after a timeout.
func (p *ConnectionProbe) Report() ConnectionProbeReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.report
	out.ElapsedMS = time.Since(p.start).Milliseconds()
	out.Events = append([]probeEvent{}, out.Events...)
	return out
}

func safeProbeAddress(address string) string {
	host, port, err := net.SplitHostPort(address)
	if err != nil || len(host) == 0 || len(host) > 253 {
		return ""
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return ""
	}
	if net.ParseIP(host) == nil && strings.ContainsFunc(host, func(r rune) bool {
		return !(r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) {
		return ""
	}
	return net.JoinHostPort(host, port)
}

// Only typed errors and fixed messages are safe to log. URL, proxy and server
// error strings can embed credentials, request data or a local filesystem path.
func safeProbeError(err error) string {
	if err == nil {
		return ""
	}
	switch e := err.(type) {
	case *url.Error:
		return safeProbeError(e.Err)
	case *net.OpError:
		return e.Op + ": " + safeProbeError(e.Err)
	case *os.SyscallError:
		return e.Syscall + ": " + safeProbeError(e.Err)
	case syscall.Errno:
		return fmt.Sprintf("errno %d: %s", e, e.Error())
	case *net.DNSError:
		if e.IsTimeout {
			return "DNS lookup timed out"
		}
		if e.IsNotFound {
			return "DNS name not found"
		}
		return "DNS lookup failed"
	case *json.SyntaxError:
		return fmt.Sprintf("invalid JSON at byte %d", e.Offset)
	case *json.UnmarshalTypeError:
		return fmt.Sprintf("unexpected JSON type at byte %d", e.Offset)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "context deadline exceeded"
	case errors.Is(err, context.Canceled):
		return "context canceled"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected EOF"
	case errors.Is(err, io.EOF):
		return "EOF"
	}
	return fmt.Sprintf("%T", err)
}

func probeResponseError(message string) string {
	for _, code := range []string{"SQLITE_BUSY", "SQLITE_LOCKED", "SQLITE_IOERR", "SQLITE_FULL", "SQLITE_READONLY", "SQLITE_CANTOPEN"} {
		if strings.Contains(message, code) {
			return code
		}
	}
	return "storage rejected request"
}
