package main

import (
	"context"
	"encoding/binary"
	"errors"
	"math/bits"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/boxrelay"
	"pinming-remote/internal/boxrelayclient"
	"pinming-remote/internal/boxrelaydriver"
)

type probeFlow struct {
	port   uint16
	target netip.AddrPort
}
type hostLimits struct {
	attemptMu      sync.Mutex
	attemptWindow  time.Time
	attempts       int
	probes         chan struct{}
	register       chan struct{}
	serverFlows    chan struct{}
	memberReady    *atomic.Bool
	sent, received atomic.Uint64
}

// Bound speculative gateway handshakes across every network on this host.
func (h *hostLimits) allowServerAttempt(now time.Time) bool {
	h.attemptMu.Lock()
	defer h.attemptMu.Unlock()
	if now.Sub(h.attemptWindow) >= time.Second {
		h.attemptWindow = now
		h.attempts = 0
	}
	if h.attempts >= 4 {
		return false
	}
	h.attempts++
	return true
}

type packetLink struct {
	local   boxrelayclient.Local
	engine  *boxrelay.Engine
	driver  *boxrelaydriver.Group
	udp     *net.UDPConn
	limits  *hostLimits
	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	lease   atomic.Pointer[time.Time]
	mu      sync.Mutex
	bypass  map[probeFlow]time.Time
}

// Pin both the IP and the interface. Packet-info must also match on receipt,
// including on machines configured with Windows weak-host receive enabled.
func socketOptions(index int, pktinfo bool) func(string, string, syscall.RawConn) error {
	return func(_, _ string, conn syscall.RawConn) error {
		var sockErr error
		err := conn.Control(func(fd uintptr) {
			sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, 31, int(bits.ReverseBytes32(uint32(index))))
			if sockErr == nil && pktinfo {
				// Go's default UDP socket enables broadcast. Never let an
				// erroneously assigned subnet broadcast fan out a relay frame.
				sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, windows.SO_BROADCAST, 0)
			}
			if sockErr == nil && pktinfo {
				sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, windows.IP_PKTINFO, 1)
			}
		})
		return errors.Join(err, sockErr)
	}
}
func openLink(parent context.Context, l boxrelayclient.Local, e *boxrelay.Engine, filters []string, expires time.Time, limits *hostLimits) (*packetLink, error) {
	lc := net.ListenConfig{Control: socketOptions(l.IfIndex, true)}
	pc, err := lc.ListenPacket(parent, "udp4", netip.AddrPortFrom(l.IP, boxrelay.Port).String())
	if err != nil {
		return nil, &boxrelaydriver.SetupFailure{Stage: "udp_socket", Cause: err}
	}
	u := pc.(*net.UDPConn)
	if err = u.SetReadBuffer(128 << 10); err != nil {
		u.Close()
		return nil, &boxrelaydriver.SetupFailure{Stage: "udp_receive_buffer", Cause: err}
	}
	if err = u.SetWriteBuffer(128 << 10); err != nil {
		u.Close()
		return nil, &boxrelaydriver.SetupFailure{Stage: "udp_send_buffer", Cause: err}
	}
	d, err := boxrelaydriver.OpenGroup(filters, l.IfIndex)
	if err != nil {
		u.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	link := &packetLink{local: l, engine: e, driver: d, udp: u, limits: limits, ctx: ctx, cancel: cancel, bypass: make(map[probeFlow]time.Time)}
	link.lease.Store(&expires)
	link.workers.Add(2)
	go func() { defer link.workers.Done(); defer cancel(); _ = d.Capture(link.capture) }()
	go func() { defer link.workers.Done(); defer cancel(); link.receive() }()
	return link, nil
}
func (l *packetLink) close() {
	l.cancel()
	l.udp.Close()
	l.driver.StopCapture()
	l.workers.Wait()
	l.driver.Close()
}
func (l *packetLink) valid(now time.Time) bool {
	until := l.lease.Load()
	return l.ctx.Err() == nil && until != nil && now.Before(*until)
}
func (l *packetLink) emit(a boxrelay.Action) bool {
	if !l.limits.memberReady.Load() || !l.valid(time.Now()) || !a.To.Is4() || len(a.Datagram) == 0 {
		return false
	}
	n, err := l.udp.WriteToUDPAddrPort(a.Datagram, netip.AddrPortFrom(a.To, boxrelay.Port))
	if err != nil {
		return false
	}
	l.limits.sent.Add(uint64(n))
	return n == len(a.Datagram)
}
func (l *packetLink) capture(p []byte) bool {
	now := time.Now()
	if !l.valid(now) || len(p) < 40 || p[0] != 0x45 || p[9] != 6 {
		return false
	}
	dst := netip.AddrFrom4([4]byte(p[16:20]))
	port := binary.BigEndian.Uint16(p[22:24])
	flow := probeFlow{binary.BigEndian.Uint16(p[20:22]), netip.AddrPortFrom(dst, port)}
	l.mu.Lock()
	bypass := now.Before(l.bypass[flow])
	l.mu.Unlock()
	if bypass {
		return false
	}
	if p[33]&0x17 == 0x02 {
		l.engine.ObserveTCP(dst, port, now)
	}
	if a, claimed := l.engine.Send(p, now); claimed {
		return l.emit(a)
	}
	return false
}
func (l *packetLink) receive() {
	buf := make([]byte, boxrelay.MaxDatagram+1)
	var oob [128]byte
	for {
		n, on, flags, from, err := l.udp.ReadMsgUDPAddrPort(buf, oob[:])
		if err != nil {
			if errors.Is(err, windows.WSAEMSGSIZE) || errors.Is(err, windows.WSAECONNRESET) {
				continue
			}
			return
		}
		now := time.Now()
		if !l.limits.memberReady.Load() || flags != 0 || n > boxrelay.MaxDatagram || from.Port() != boxrelay.Port || !l.valid(now) || !matchesInterface(oob[:on], l.local.IP, l.local.IfIndex) {
			continue
		}
		for _, a := range l.engine.Receive(from.Addr(), buf[:n], now) {
			if !l.valid(time.Now()) {
				break
			}
			if len(a.Packet) > 0 {
				if l.driver.Inbound(a.Packet) == nil {
					l.limits.received.Add(uint64(len(a.Packet)))
				}
			} else {
				l.emit(a)
			}
		}
	}
}
func (l *packetLink) tick(now time.Time) []boxrelay.Action {
	var sent []boxrelay.Action
	if !l.valid(now) {
		return nil
	}
	for _, a := range l.engine.Tick(now) {
		if !a.CheckTCP.IsValid() {
			if l.emit(a) && a.ProbeTarget.IsValid() {
				sent = append(sent, a)
			}
			continue
		}
		select {
		case l.limits.probes <- struct{}{}:
			l.workers.Add(1)
			go func(a boxrelay.Action) { defer l.workers.Done(); defer func() { <-l.limits.probes }(); l.check(a) }(a)
		default:
		}
	}
	return sent
}

// Reserve an ephemeral port and exclude only this exact TCP tuple from the
// relay decision before the native SYN can be captured. A local bind collision
// is inconclusive. It must not count toward consecutive network failures.
func (l *packetLink) check(a boxrelay.Action) {
	ctx, cancel := context.WithTimeout(l.ctx, 2300*time.Millisecond)
	defer cancel()
	addr := &net.TCPAddr{IP: net.IP(l.local.IP.AsSlice())}
	temp, err := net.ListenTCP("tcp4", addr)
	if err != nil {
		return
	}
	port := temp.Addr().(*net.TCPAddr).Port
	f := probeFlow{uint16(port), a.CheckTCP}
	now := time.Now()
	l.mu.Lock()
	for k, end := range l.bypass {
		if !now.Before(end) {
			delete(l.bypass, k)
		}
	}
	l.bypass[f] = now.Add(6 * time.Second)
	l.mu.Unlock()
	if temp.Close() != nil {
		return
	}
	addr.Port = port
	dial := net.Dialer{LocalAddr: addr, Control: socketOptions(l.local.IfIndex, false)}
	c, err := dial.DialContext(ctx, "tcp4", a.CheckTCP.String())
	if c != nil {
		c.Close()
	}
	if l.ctx.Err() != nil || !l.valid(time.Now()) {
		return
	}
	if err != nil {
		var nerr net.Error
		if !(errors.As(err, &nerr) && nerr.Timeout()) && !errors.Is(err, windows.WSAECONNREFUSED) && !errors.Is(err, windows.WSAEHOSTUNREACH) && !errors.Is(err, windows.WSAENETUNREACH) {
			return
		}
	}
	l.engine.DirectResultID(a.CheckTCP, a.CheckID, err == nil, time.Now())
}
