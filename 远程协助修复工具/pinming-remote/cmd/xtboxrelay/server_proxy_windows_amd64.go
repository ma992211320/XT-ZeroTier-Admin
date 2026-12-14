//go:build windows && amd64

package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"pinming-remote/internal/boxrelayclient"
	"pinming-remote/internal/boxrelaydriver"
	"pinming-remote/internal/boxrelaystream"
)

type serverDialer interface {
	Dial(context.Context, netip.AddrPort) (net.Conn, error)
}
type flowDivert interface {
	CaptureDirections(func([]byte, bool, uint32) bool) error
	Inbound([]byte) error
	StopCapture()
	Close()
}
type serverHook struct {
	listen  *net.TCPListener
	address netip.AddrPort
	divert  flowDivert
}
type redirectedFlow struct {
	ctx                        context.Context
	cancel                     context.CancelFunc
	key                        serverFlowKey
	seq, pid                   uint32
	alias                      netip.AddrPort
	hook                       *serverHook
	committed, listenerReplied bool
	handoffDone                bool // guarded by serverProxy.mu
	local                      *net.TCPConn
	accepted                   chan struct{}
}
type serverProxy struct {
	local         boxrelayclient.Local
	task          *networkTask
	client        serverDialer
	ctx           context.Context
	cancel        context.CancelFunc
	observers     []*boxrelaydriver.Handle
	targets       []netip.AddrPort
	prefix        netip.Prefix
	limits        *hostLimits
	wg            sync.WaitGroup
	mu            sync.Mutex
	flows         map[serverFlowKey]*redirectedFlow
	observed      map[serverFlowKey]observedSYN
	cooldown      map[netip.AddrPort]time.Time
	sweepAt       time.Time
	owner         func(netip.AddrPort, netip.AddrPort) uint32
	openHook      func(boxrelayclient.Local, serverFlowKey) (*serverHook, error)
	reportHandoff func(int, string)
}

func serverObservationFilters(l boxrelayclient.Local, targets []netip.AddrPort, prefix netip.Prefix) []string {
	var filters []string
	makeFilter := func(out, in string) string {
		return fmt.Sprintf("ip and tcp and !loopback and !impostor and ifIdx == %d and (tcp.Syn or tcp.Rst or tcp.Fin) and ((outbound and ip.SrcAddr == %s and (%s)) or (inbound and ip.DstAddr == %s and (%s)))", l.IfIndex, l.IP, out, l.IP, in)
	}
	if prefix.IsValid() {
		first, last := prefixBounds(prefix)
		filters = append(filters, makeFilter(fmt.Sprintf("ip.DstAddr >= %s and ip.DstAddr <= %s", first, last), fmt.Sprintf("ip.SrcAddr >= %s and ip.SrcAddr <= %s", first, last)))
	}
	var extra []netip.AddrPort
	for _, target := range targets {
		if !prefix.Contains(target.Addr()) {
			extra = append(extra, target)
		}
	}
	for group := range slices.Chunk(extra, 16) {
		var out, in []string
		for _, target := range group {
			out = append(out, fmt.Sprintf("(ip.DstAddr == %s and tcp.DstPort == %d)", target.Addr(), target.Port()))
			in = append(in, fmt.Sprintf("(ip.SrcAddr == %s and tcp.SrcPort == %d)", target.Addr(), target.Port()))
		}
		filters = append(filters, makeFilter(strings.Join(out, " or "), strings.Join(in, " or ")))
	}
	return filters
}
func openServerProxy(ctx context.Context, t *networkTask, c *boxrelaystream.Client, targets []netip.AddrPort, prefix netip.Prefix, limits *hostLimits, report func(int, string)) (*serverProxy, error) {
	child, cancel := context.WithCancel(ctx)
	p := &serverProxy{local: t.local, task: t, client: c, ctx: child, cancel: cancel, targets: slices.Clone(targets), prefix: prefix, limits: limits, reportHandoff: report,
		flows: make(map[serverFlowKey]*redirectedFlow), observed: make(map[serverFlowKey]observedSYN), cooldown: make(map[netip.AddrPort]time.Time), owner: pendingTCPOwner, openHook: openServerHook}
	for _, filter := range serverObservationFilters(t.local, targets, prefix) {
		h, err := boxrelaydriver.OpenObserver(filter, t.local.IfIndex)
		if err != nil {
			p.close()
			return nil, err
		}
		p.observers = append(p.observers, h)
	}
	for _, h := range p.observers {
		p.wg.Add(1)
		go func() { defer p.wg.Done(); defer cancel(); _ = h.ObserveDirections(p.observe) }()
	}
	return p, nil
}
func (p *serverProxy) close() {
	p.cancel()
	for _, h := range p.observers {
		h.StopCapture()
	}
	p.wg.Wait()
	for _, h := range p.observers {
		h.Close()
	}
}

// Only this single application tuple and this private listener port are ever
// diverted. Traffic from another socket to the same server stays in the kernel.
func exactServerFilter(l boxrelayclient.Local, k serverFlowKey, port uint16) string {
	return fmt.Sprintf("ip and tcp and ((inbound and ip.DstAddr == %s and tcp.DstPort == %d) or (outbound and ip.SrcAddr == %s and tcp.SrcPort == %d) or (!loopback and !impostor and ifIdx == %d and ((outbound and ip.SrcAddr == %s and tcp.SrcPort == %d and ip.DstAddr == %s and tcp.DstPort == %d) or (inbound and ip.SrcAddr == %s and tcp.SrcPort == %d and ip.DstAddr == %s and tcp.DstPort == %d))))", l.IP, port, l.IP, port, l.IfIndex, l.IP, k.local, k.target.Addr(), k.target.Port(), k.target.Addr(), k.target.Port(), l.IP, k.local)
}
func openServerHook(l boxrelayclient.Local, key serverFlowKey) (*serverHook, error) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IP(l.IP.AsSlice())})
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().(*net.TCPAddr).AddrPort()
	if addr.Port() == key.local {
		ln.Close()
		return nil, errors.New("private listener overlaps the application socket")
	}
	h, err := boxrelaydriver.OpenRedirect(exactServerFilter(l, key, addr.Port()), l.IfIndex)
	if err != nil {
		ln.Close()
		return nil, err
	}
	return &serverHook{ln, addr, h}, nil
}

func (p *serverProxy) observe(raw []byte, out bool, index uint32) {
	if p.ctx.Err() != nil || index != uint32(p.local.IfIndex) {
		return
	}
	s, ok := parseRedirect(raw)
	if !ok {
		return
	}
	var key serverFlowKey
	if out {
		if s.src.Addr() != p.local.IP {
			return
		}
		key = serverFlowKey{s.src.Port(), s.dst}
	} else {
		if s.dst.Addr() != p.local.IP {
			return
		}
		key = serverFlowKey{s.dst.Port(), s.src}
	}
	if !allowedServerTarget(p.local.IP, key.target, p.targets, p.prefix) {
		return
	}
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if f := p.flows[key]; f != nil {
		newSYN := out && s.flags&0x17 == 0x02 && s.seq != f.seq
		if newSYN || (!f.committed && nativeFinished(raw, s, out, f.seq)) {
			f.cancel()
		}
		return
	}
	if !out {
		if s.flags&(0x02|0x04|0x01) != 0 {
			delete(p.observed, key)
		}
		return
	}
	if s.flags&0x17 != 0x02 || len(raw) != s.tcp+int(raw[s.tcp+12]>>4)*4 {
		return
	}
	for _, other := range p.flows {
		if other.hook != nil && key.local == other.hook.address.Port() {
			return
		}
	}
	if p.prefersMember(key) {
		delete(p.observed, key)
		return
	}
	if !now.Before(p.sweepAt) {
		p.sweepAt = now.Add(time.Second)
		for k, v := range p.observed {
			if now.Sub(v.last) > 45*time.Second {
				delete(p.observed, k)
			}
		}
		for k, t := range p.cooldown {
			if !now.Before(t) {
				delete(p.cooldown, k)
			}
		}
	}
	obs, seen := p.observed[key]
	if !seen && len(p.observed) >= 256 {
		return
	}
	failed := obs.failed(s.seq, now)
	p.observed[key] = obs
	if !failed || now.Before(p.cooldown[key.target]) || len(p.cooldown) >= 256 {
		return
	}
	select {
	case p.limits.serverFlows <- struct{}{}:
	default:
		return
	}
	if !p.limits.allowServerAttempt(now) {
		<-p.limits.serverFlows
		return
	}
	var random [2]byte
	rand.Read(random[:])
	fork, cancel := context.WithCancel(p.ctx)
	f := &redirectedFlow{ctx: fork, cancel: cancel, key: key, seq: s.seq, alias: netip.AddrPortFrom(key.target.Addr(), 0x8000|binary.BigEndian.Uint16(random[:])), accepted: make(chan struct{})}
	p.flows[key] = f
	delete(p.observed, key)
	p.cooldown[key.target] = now.Add(3 * time.Second)
	p.wg.Add(1)
	go func() { defer p.wg.Done(); p.serve(f) }()
}

func nativeFinished(raw []byte, s redirectSegment, out bool, seq uint32) bool {
	if s.flags&(0x04|0x01) != 0 {
		return true
	}
	if out {
		return s.flags&0x10 != 0
	}
	return s.flags&0x12 == 0x12 && binary.BigEndian.Uint32(raw[s.tcp+8:]) == seq+1
}
func (p *serverProxy) prefersMember(key serverFlowKey) bool {
	m := p.task.memberLink.Load()
	if m == nil {
		return false
	}
	now := time.Now()
	m.mu.Lock()
	bypass := now.Before(m.bypass[probeFlow{key.local, key.target}])
	m.mu.Unlock()
	if bypass {
		return true
	}
	for _, route := range m.engine.Status(now) {
		if route.Target == key.target && (route.State == "trial" || route.State == "confirmed") {
			return true
		}
	}
	return false
}

// Caller holds p.mu. The journal setter only replaces one in-memory value.
// Accept, failures and timeout share this terminal transition. Teardown and
// ordinary packets cannot publish a second result for the same handoff.
func (p *serverProxy) finishHandoffLocked(f *redirectedFlow, result string) {
	if f.handoffDone || f.pid == 0 || f.ctx.Err() != nil || p.ctx.Err() != nil {
		return
	}
	f.handoffDone = true
	if p.reportHandoff != nil {
		p.reportHandoff(p.local.IfIndex, result)
	}
}

// SYN_SENT disappearing has several explanations, including native success.
// Only a different positive PID proves that a different owner took the tuple.
func (p *serverProxy) sameOwnerLocked(f *redirectedFlow, pid uint32) bool {
	if pid != 0 && pid != f.pid {
		p.finishHandoffLocked(f, "owner_changed")
	}
	return pid == f.pid
}

// Read the system TCP table outside the capture lock when no packet is held.
func (p *serverProxy) pendingHandoff(f *redirectedFlow, app netip.AddrPort, failure string) bool {
	if f.ctx.Err() != nil || p.prefersMember(f.key) {
		return false
	}
	pid := p.owner(app, f.key.target)
	p.mu.Lock()
	defer p.mu.Unlock()
	if f.ctx.Err() != nil || !p.sameOwnerLocked(f, pid) {
		return false
	}
	if failure != "" {
		p.finishHandoffLocked(f, failure)
		return false
	}
	return true
}

func (p *serverProxy) captureFlow(f *redirectedFlow, h *serverHook, raw []byte, out bool, index uint32) bool {
	s, ok := parseRedirect(raw)
	if !ok {
		return false
	}
	if !out && s.dst == h.address {
		return true
	} // Public access to the private listener.
	app := netip.AddrPortFrom(p.local.IP, f.key.local)
	p.mu.Lock()
	defer p.mu.Unlock()
	if out && s.src == h.address {
		if f.committed && s.dst == f.alias && f.ctx.Err() == nil {
			if s.flags&0x17 == 0x12 && binary.BigEndian.Uint32(raw[s.tcp+8:]) == f.seq+1 {
				f.listenerReplied = true
			}
			if h.divert.Inbound(s.reflected(raw, f.key.target, app)) != nil {
				p.finishHandoffLocked(f, "packet_inject_failed")
				f.cancel()
			}
		}
		return true
	}
	if index != uint32(p.local.IfIndex) || (out && (s.src != app || s.dst != f.key.target)) || (!out && (s.dst != app || s.src != f.key.target)) {
		return false
	}
	if out && s.flags&0x17 == 0x02 && s.seq != f.seq {
		f.committed = false
		f.cancel()
		return false
	}
	if !f.committed {
		if f.ctx.Err() != nil {
			return false
		}
		if nativeFinished(raw, s, out, f.seq) {
			f.cancel()
			return false
		}
		if !out || s.flags&0x17 != 0x02 || s.seq != f.seq || len(raw) != s.tcp+int(raw[s.tcp+12]>>4)*4 {
			return false
		}
		// Use this newly captured retransmission, never a cached SYN. Recheck
		// both owner and SYN_SENT after the exact filter started receiving.
		if p.prefersMember(f.key) || !p.sameOwnerLocked(f, p.owner(app, f.key.target)) {
			f.cancel()
			return false
		}
		if h.divert.Inbound(s.reflected(raw, f.alias, h.address)) != nil {
			p.finishHandoffLocked(f, "packet_inject_failed")
			f.cancel()
			return false
		}
		f.committed = true
		return true
	}
	if out && f.ctx.Err() == nil {
		if h.divert.Inbound(s.reflected(raw, f.alias, h.address)) != nil {
			p.finishHandoffLocked(f, "packet_inject_failed")
			f.cancel()
		}
	}
	return true
}
func (p *serverProxy) serve(f *redirectedFlow) {
	defer func() {
		f.cancel()
		p.mu.Lock()
		if p.flows[f.key] == f {
			delete(p.flows, f.key)
		}
		p.mu.Unlock()
		<-p.limits.serverFlows
	}()
	app := netip.AddrPortFrom(p.local.IP, f.key.local)
	f.pid = p.owner(app, f.key.target)
	if f.pid == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(f.ctx, 8*time.Second)
	remote, err := p.client.Dial(ctx, f.key.target)
	cancel()
	if err != nil {
		p.pendingHandoff(f, app, "gateway_failed")
		return
	}
	defer remote.Close()
	if !p.pendingHandoff(f, app, "") {
		return
	}
	hook, err := p.openHook(p.local, f.key)
	if err != nil {
		p.pendingHandoff(f, app, "listener_open_failed")
		return
	}
	p.mu.Lock()
	f.hook = hook
	p.mu.Unlock()
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		_ = hook.divert.CaptureDirections(func(raw []byte, out bool, index uint32) bool { return p.captureFlow(f, hook, raw, out, index) })
		p.mu.Lock()
		p.finishHandoffLocked(f, "capture_failed")
		f.cancel()
		p.mu.Unlock()
	}()
	go func() { defer workers.Done(); p.acceptFlow(f, hook) }()
	defer func() {
		f.cancel()
		hook.listen.Close()
		hook.divert.StopCapture()
		workers.Wait()
		p.mu.Lock()
		local := f.local
		p.mu.Unlock()
		if local != nil {
			local.Close()
		}
		hook.divert.Close()
	}()
	timer := time.NewTimer(18 * time.Second)
	defer timer.Stop()
	select {
	case <-f.accepted:
	case <-timer.C:
		if !p.handoffTimeout(f) {
			return
		}
	case <-f.ctx.Done():
		return
	}
	local := f.local
	joined := make(chan error, 2)
	copyHalf := func(dst, src net.Conn) {
		_, e := io.Copy(dst, src)
		if e == nil {
			if half, ok := dst.(interface{ CloseWrite() error }); ok {
				e = half.CloseWrite()
			}
		}
		joined <- e
	}
	stop := context.AfterFunc(f.ctx, func() { remote.Close(); local.Close() })
	defer stop()
	go copyHalf(remote, local)
	go copyHalf(local, remote)
	if e := <-joined; e != nil {
		remote.Close()
		local.Close()
	}
	<-joined
	local.Close()
	select {
	case <-f.ctx.Done():
	case <-time.After(2 * time.Second):
	}
}

// A simultaneous Accept and deadline is resolved under the same lock as the
// packet and socket callbacks. No packet can advance a timed-out handoff.
func (p *serverProxy) handoffTimeout(f *redirectedFlow) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if f.local != nil {
		return true
	}
	switch {
	case f.listenerReplied:
		p.finishHandoffLocked(f, "listener_accept_timeout")
	case f.committed:
		p.finishHandoffLocked(f, "listener_synack_timeout")
	default:
		p.finishHandoffLocked(f, "wait_fresh_syn_timeout")
	}
	f.cancel()
	return false
}

func (p *serverProxy) acceptFlow(f *redirectedFlow, h *serverHook) {
	for {
		c, err := h.listen.AcceptTCP()
		if err != nil {
			p.mu.Lock()
			p.finishHandoffLocked(f, "listener_accept_failed")
			p.mu.Unlock()
			return
		}
		p.mu.Lock()
		ok := c.RemoteAddr().(*net.TCPAddr).AddrPort() == f.alias && f.committed && f.listenerReplied && f.local == nil && f.ctx.Err() == nil
		if ok {
			f.local = c
			p.finishHandoffLocked(f, "listener_accepted")
			close(f.accepted)
		}
		p.mu.Unlock()
		if ok {
			return
		}
		c.Close()
	}
}
