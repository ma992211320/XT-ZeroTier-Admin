package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/boxrelayclient"
)

type testGateway func(context.Context, netip.AddrPort) (net.Conn, error)

func (g testGateway) Dial(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	return g(ctx, addr)
}

type testExactPacket struct {
	bytes  []byte
	out    bool
	index  uint32
	result chan bool
}
type testExactHook struct {
	packets   chan testExactPacket
	inbound   chan []byte
	stopped   chan struct{}
	once      sync.Once
	injectErr error
}

func newTestExact() *testExactHook {
	return &testExactHook{packets: make(chan testExactPacket), inbound: make(chan []byte, 8), stopped: make(chan struct{})}
}
func (h *testExactHook) CaptureDirections(fn func([]byte, bool, uint32) bool) error {
	for {
		select {
		case <-h.stopped:
			return nil
		case v := <-h.packets:
			v.result <- fn(v.bytes, v.out, v.index)
		}
	}
}
func (h *testExactHook) Inbound(b []byte) error {
	if h.injectErr != nil {
		return h.injectErr
	}
	h.inbound <- b
	return nil
}
func (h *testExactHook) StopCapture() { h.once.Do(func() { close(h.stopped) }) }
func (h *testExactHook) Close()       {}
func (h *testExactHook) packet(t *testing.T, b []byte, out bool) bool {
	t.Helper()
	s := testExactPacket{b, out, 4, make(chan bool, 1)}
	select {
	case h.packets <- s:
	case <-h.stopped:
		return false
	case <-time.After(time.Second):
		t.Fatal("exact handle not listening")
	}
	select {
	case v := <-s.result:
		return v
	case <-time.After(time.Second):
		t.Fatal("exact handle did not decide")
		return false
	}
}

var testAppAddr = netip.MustParseAddrPort("192.168.42.21:53022")
var testPeerAddr = netip.MustParseAddrPort("192.168.42.138:9993")

func testProxy(g testGateway) *serverProxy {
	ctx, cancel := context.WithCancel(context.Background())
	return &serverProxy{local: boxrelayclient.Local{IP: testAppAddr.Addr(), IfIndex: 4}, task: &networkTask{}, ctx: ctx, cancel: cancel,
		limits: &hostLimits{serverFlows: make(chan struct{}, 2)}, targets: []netip.AddrPort{testPeerAddr}, client: g, owner: func(netip.AddrPort, netip.AddrPort) uint32 { return 909 },
		flows: map[serverFlowKey]*redirectedFlow{}, observed: map[serverFlowKey]observedSYN{}, cooldown: map[netip.AddrPort]time.Time{}}
}
func observedRetry(p *serverProxy) {
	k := serverFlowKey{testAppAddr.Port(), testPeerAddr}
	p.mu.Lock()
	p.observed[k] = observedSYN{seq: 123, first: time.Now().Add(-3 * time.Second), last: time.Now().Add(-3 * time.Second), attempts: 1}
	p.mu.Unlock()
	p.observe(testSegment(testAppAddr, testPeerAddr, 2, 123, nil), true, 4)
}
func nativeSynAck() []byte {
	ack := testSegment(testPeerAddr, testAppAddr, 0x12, 333, nil)
	binary.BigEndian.PutUint32(ack[28:], 124)
	return ack
}

type testHandoff struct {
	index  int
	result string
}

func watchHandoff(p *serverProxy) chan testHandoff {
	results := make(chan testHandoff, 8)
	p.reportHandoff = func(index int, result string) { results <- testHandoff{index, result} }
	return results
}

func expectHandoff(t *testing.T, results <-chan testHandoff, want string) {
	t.Helper()
	if want != "" {
		select {
		case got := <-results:
			if got.index != 4 || got.result != want {
				t.Fatalf("handoff = %+v, want interface 4 and %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("no handoff for %s", want)
		}
	}
	select {
	case extra := <-results:
		t.Fatalf("unexpected extra handoff: %+v", extra)
	default:
	}
}

func TestAuthorizedWindowsFallbackAndNativeProbeExclusion(t *testing.T) {
	calls := 0
	p := testProxy(func(context.Context, netip.AddrPort) (net.Conn, error) {
		calls++
		return nil, errors.New("gateway offline")
	})
	defer p.close()
	results := watchHandoff(p)
	p.openHook = func(boxrelayclient.Local, serverFlowKey) (*serverHook, error) {
		t.Error("failed gateway opened divert")
		return nil, errors.New("unexpected")
	}
	m := &packetLink{bypass: map[probeFlow]time.Time{{testAppAddr.Port(), testPeerAddr}: time.Now().Add(time.Minute)}}
	p.task.memberLink.Store(m)
	observedRetry(p)
	p.task.memberLink.Store(nil)
	p.observe(testSegment(testAppAddr, testPeerAddr, 2, 123, nil), true, 9)
	if len(p.observed) != 0 || len(p.flows) != 0 {
		t.Fatal("probe or wrong interface became a candidate")
	}
	p.observe(testSegment(testAppAddr, netip.AddrPortFrom(testPeerAddr.Addr(), 445), 2, 123, nil), true, 4)
	if len(p.observed) != 0 {
		t.Fatal("unauthorized static target")
	}
	observedRetry(p)
	p.wg.Wait()
	if calls != 1 || len(p.flows) != 0 || len(p.limits.serverFlows) != 0 {
		t.Fatal("failed attempt kept resources")
	}
	expectHandoff(t, results, "gateway_failed")
}

func TestNativeResponseCancelsSpeculativeServerDial(t *testing.T) {
	started := make(chan struct{})
	p := testProxy(func(c context.Context, _ netip.AddrPort) (net.Conn, error) {
		close(started)
		<-c.Done()
		return nil, c.Err()
	})
	defer p.close()
	results := watchHandoff(p)
	p.openHook = func(boxrelayclient.Local, serverFlowKey) (*serverHook, error) {
		t.Error("healthy connection diverted")
		return nil, errors.New("unexpected")
	}
	observedRetry(p)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("3s Windows retry missing")
	}
	p.observe(nativeSynAck(), false, 4)
	p.wg.Wait()
	if len(p.flows) != 0 {
		t.Fatal("pending gateway remained")
	}
	expectHandoff(t, results, "")
}

func installTestHook(t *testing.T, p *serverProxy) (*testExactHook, chan netip.AddrPort) {
	t.Helper()
	exact := newTestExact()
	opened := make(chan netip.AddrPort, 1)
	p.openHook = func(l boxrelayclient.Local, k serverFlowKey) (*serverHook, error) {
		ln, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			return nil, e
		}
		addr := netip.AddrPortFrom(l.IP, ln.Addr().(*net.TCPAddr).AddrPort().Port())
		opened <- addr
		return &serverHook{ln, addr, exact}, nil
	}
	return exact, opened
}

func TestWindowsTransparentGatewayExchange(t *testing.T) {
	upstream, service := net.Pipe()
	defer service.Close()
	p := testProxy(func(_ context.Context, d netip.AddrPort) (net.Conn, error) {
		if d != testPeerAddr {
			t.Error(d)
		}
		return upstream, nil
	})
	defer p.close()
	exact, opened := installTestHook(t, p)
	observedRetry(p)
	var addr netip.AddrPort
	select {
	case addr = <-opened:
	case <-time.After(time.Second):
		t.Fatal("missing exact handle")
	}
	select {
	case <-exact.inbound:
		t.Fatal("a stale SYN was injected on 101")
	default:
	}
	if exact.packet(t, testSegment(netip.AddrPortFrom(testAppAddr.Addr(), 56999), testPeerAddr, 2, 123, nil), true) {
		t.Fatal("another application tuple was affected")
	}
	if !exact.packet(t, testSegment(testAppAddr, testPeerAddr, 2, 123, nil), true) {
		t.Fatal("live post-arm retransmission not claimed")
	}
	reflected, _ := parseRedirect(<-exact.inbound)
	if reflected.dst != addr || reflected.src.Addr() != testPeerAddr.Addr() || reflected.seq != 123 {
		t.Fatal("incorrect local SYN")
	}
	reply := testSegment(addr, reflected.src, 0x12, 333, nil)
	binary.BigEndian.PutUint32(reply[28:], 124)
	if !exact.packet(t, reply, true) {
		t.Fatal("listener reply leaked")
	}
	translated, _ := parseRedirect(<-exact.inbound)
	if translated.src != testPeerAddr || translated.dst != testAppAddr {
		t.Fatal("original tuple lost")
	}
	// Use a real TCP pair to exercise stream forwarding; the kernel's handling
	// of the injected SYN and Defender policy require a native WinDivert host.
	ln, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	app, e := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
	if e != nil {
		t.Fatal(e)
	}
	defer app.Close()
	local, e := ln.AcceptTCP()
	if e != nil {
		t.Fatal(e)
	}
	p.mu.Lock()
	f := p.flows[serverFlowKey{testAppAddr.Port(), testPeerAddr}]
	f.local = local
	close(f.accepted)
	p.mu.Unlock()
	deadline := time.Now().Add(4 * time.Second)
	service.SetDeadline(deadline)
	app.SetDeadline(deadline)
	go app.Write([]byte("request"))
	buf := make([]byte, 7)
	if _, e := io.ReadFull(service, buf); e != nil || string(buf) != "request" {
		t.Fatal(e, string(buf))
	}
	go service.Write([]byte("returns"))
	if _, e := io.ReadFull(app, buf); e != nil || string(buf) != "returns" {
		t.Fatal(e, string(buf))
	}
	p.cancel()
	p.wg.Wait()
}
func TestArmedPortReuseAndLateNativeWin(t *testing.T) {
	for _, mode := range []string{"same-tuple-new-ISN", "native-wins-before-arm-commit", "socket-owner-changed"} {
		t.Run(mode, func(t *testing.T) {
			remote, end := net.Pipe()
			defer end.Close()
			p := testProxy(func(context.Context, netip.AddrPort) (net.Conn, error) { return remote, nil })
			defer p.close()
			results := watchHandoff(p)
			calls := 0
			p.owner = func(netip.AddrPort, netip.AddrPort) uint32 {
				calls++
				if mode == "socket-owner-changed" && calls == 3 {
					return 991
				}
				return 909
			}
			exact, opened := installTestHook(t, p)
			observedRetry(p)
			select {
			case <-opened:
			case <-time.After(time.Second):
				t.Fatal("didn't arm")
			}
			b, out := testSegment(testAppAddr, testPeerAddr, 2, 123, nil), true
			if mode == "same-tuple-new-ISN" {
				b = testSegment(testAppAddr, testPeerAddr, 2, 124, nil)
			}
			if mode == "native-wins-before-arm-commit" {
				b = nativeSynAck()
				out = false
			}
			if exact.packet(t, b, out) {
				t.Fatal("unrelated or successful native flow was claimed")
			}
			p.wg.Wait()
			if len(exact.inbound) != 0 {
				t.Fatal("stale SYN injected")
			}
			if mode == "socket-owner-changed" {
				expectHandoff(t, results, "owner_changed")
			} else {
				expectHandoff(t, results, "")
			}
		})
	}
}

func TestServerHandoffTerminalStages(t *testing.T) {
	for _, stage := range []string{"wait_fresh_syn_timeout", "listener_synack_timeout", "listener_accept_timeout", "packet_inject_failed", "capture_failed", "listener_accept_failed", "listener_open_failed", "service_stop", "initial_no_owner"} {
		t.Run(stage, func(t *testing.T) {
			remote, end := net.Pipe()
			defer remote.Close()
			defer end.Close()
			p := testProxy(func(context.Context, netip.AddrPort) (net.Conn, error) { return remote, nil })
			defer p.close()
			results := watchHandoff(p)
			exact, opened := installTestHook(t, p)
			if stage == "initial_no_owner" {
				p.owner = func(netip.AddrPort, netip.AddrPort) uint32 { return 0 }
				observedRetry(p)
				p.wg.Wait()
				expectHandoff(t, results, "")
				return
			}
			if stage == "listener_open_failed" {
				p.openHook = func(boxrelayclient.Local, serverFlowKey) (*serverHook, error) {
					return nil, errors.New("mock open failure")
				}
				observedRetry(p)
				p.wg.Wait()
				expectHandoff(t, results, stage)
				return
			}
			if stage == "packet_inject_failed" {
				exact.injectErr = errors.New("mock send failure")
			}
			observedRetry(p)
			var addr netip.AddrPort
			select {
			case addr = <-opened:
			case <-time.After(time.Second):
				t.Fatal("private listener did not open")
			}
			// A pass-through packet synchronizes with the running exact capture.
			if exact.packet(t, testSegment(netip.AddrPortFrom(testAppAddr.Addr(), 56999), testPeerAddr, 2, 123, nil), true) {
				t.Fatal("unrelated packet claimed")
			}
			key := serverFlowKey{testAppAddr.Port(), testPeerAddr}
			p.mu.Lock()
			f := p.flows[key]
			p.mu.Unlock()
			switch stage {
			case "service_stop":
				p.close()
				expectHandoff(t, results, "")
				return
			case "capture_failed":
				exact.StopCapture()
			case "listener_accept_failed":
				f.hook.listen.Close()
				expectHandoff(t, results, stage)
				p.handoffTimeout(f)
				p.wg.Wait()
				expectHandoff(t, results, "")
				return
			case "packet_inject_failed":
				if exact.packet(t, testSegment(testAppAddr, testPeerAddr, 2, 123, nil), true) {
					t.Fatal("failed injection claimed original SYN")
				}
			default:
				if stage != "wait_fresh_syn_timeout" {
					if !exact.packet(t, testSegment(testAppAddr, testPeerAddr, 2, 123, nil), true) {
						t.Fatal("post-arm retransmission not injected")
					}
					<-exact.inbound
				}
				if stage == "listener_accept_timeout" {
					reply := testSegment(addr, f.alias, 0x12, 333, nil)
					binary.BigEndian.PutUint32(reply[28:], 124)
					if !exact.packet(t, reply, true) {
						t.Fatal("listener SYNACK not handled")
					}
					<-exact.inbound
				}
				p.handoffTimeout(f)
			}
			p.wg.Wait()
			expectHandoff(t, results, stage)
		})
	}
}

func TestMatchingListenerAcceptReportsBeforeAnyBusinessBytes(t *testing.T) {
	p := testProxy(nil)
	defer p.close()
	results := watchHandoff(p)
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, stop := context.WithCancel(p.ctx)
	defer stop()
	f := &redirectedFlow{ctx: ctx, cancel: stop, pid: 909, alias: client.LocalAddr().(*net.TCPAddr).AddrPort(), committed: true, listenerReplied: true, accepted: make(chan struct{})}
	p.acceptFlow(f, &serverHook{listen: ln})
	if f.local == nil {
		t.Fatal("matching socket was not accepted")
	}
	defer f.local.Close()
	expectHandoff(t, results, "listener_accepted")
	if !p.handoffTimeout(f) {
		t.Fatal("late timer overrode a completed accept")
	}
	p.mu.Lock()
	p.finishHandoffLocked(f, "capture_failed")
	p.mu.Unlock()
	expectHandoff(t, results, "")
}

func TestConcurrentAcceptAndTimeoutPublishOneTerminalResult(t *testing.T) {
	p := testProxy(nil)
	defer p.close()
	results := watchHandoff(p)
	for trial := 0; trial < 24; trial++ {
		ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		client, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
		if err != nil {
			ln.Close()
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(p.ctx)
		f := &redirectedFlow{ctx: ctx, cancel: stop, pid: 909, alias: client.LocalAddr().(*net.TCPAddr).AddrPort(), committed: true, listenerReplied: true, accepted: make(chan struct{})}
		start, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			<-start
			p.acceptFlow(f, &serverHook{listen: ln})
		}()
		close(start)
		accepted := p.handoffTimeout(f)
		ln.Close()
		<-done
		client.Close()
		stop()
		want := "listener_accept_timeout"
		if accepted {
			f.local.Close()
			want = "listener_accepted"
		}
		expectHandoff(t, results, want)
	}
}

func TestServerScopeAndObserverFilter(t *testing.T) {
	a := testAppAddr.Addr()
	prefix := netip.MustParsePrefix("192.168.42.0/24")
	targets := []netip.AddrPort{netip.MustParseAddrPort("10.20.0.4:8443")}
	for _, tc := range []struct {
		dst     string
		allowed bool
	}{
		{"192.168.42.138:9993", true}, {"192.168.42.138:8181", true}, {"192.168.42.0:88", false}, {"192.168.42.255:88", false}, {"192.168.42.21:88", false}, {"192.168.191.1:88", false}, {"10.20.0.4:8443", true}, {"10.20.0.4:8444", false},
	} {
		if allowedServerTarget(a, netip.MustParseAddrPort(tc.dst), targets, prefix) != tc.allowed {
			t.Fatal(tc)
		}
	}
	l := boxrelayclient.Local{IP: a, IfIndex: 4}
	filters := serverObservationFilters(l, targets, prefix)
	if len(filters) != 2 || !strings.Contains(filters[0], "tcp.Syn or tcp.Rst or tcp.Fin") || !strings.Contains(filters[0], "192.168.42.255") {
		t.Fatal(filters)
	}
	exact := exactServerFilter(l, serverFlowKey{55000, testPeerAddr}, 56000)
	for _, needle := range []string{"tcp.SrcPort == 55000", "tcp.DstPort == 55000", "tcp.SrcPort == 9993", "tcp.DstPort == 9993", "tcp.DstPort == 56000", "ifIdx == 4"} {
		if !strings.Contains(exact, needle) {
			t.Fatal(exact)
		}
	}
}
func TestWinDivertCompilesFallbackFilters(t *testing.T) {
	name := os.Getenv("XTBOX_TEST_WINDIVERT_DLL")
	if name == "" {
		t.Skip("WinDivert DLL path not supplied")
	}
	dll, e := windows.LoadDLL(name)
	if e != nil {
		t.Fatal(e)
	}
	defer dll.Release()
	compile, e := dll.FindProc("WinDivertHelperCompileFilter")
	if e != nil {
		t.Fatal(e)
	}
	l := boxrelayclient.Local{IP: testAppAddr.Addr(), IfIndex: 4}
	for _, filter := range append(serverObservationFilters(l, []netip.AddrPort{netip.MustParseAddrPort("10.0.0.9:442")}, netip.MustParsePrefix("192.168.42.0/24")), exactServerFilter(l, serverFlowKey{53022, testPeerAddr}, 59999)) {
		c, e := windows.BytePtrFromString(filter)
		if e != nil {
			t.Fatal(e)
		}
		var msg *byte
		var pos uint32
		ok, _, _ := compile.Call(uintptr(unsafe.Pointer(c)), 0, 0, 0, uintptr(unsafe.Pointer(&msg)), uintptr(unsafe.Pointer(&pos)))
		if ok == 0 {
			t.Fatalf("compiler rejected at %d: %s; %s", pos, windows.BytePtrToString(msg), filter)
		}
	}
}

func TestTCPTableRequiresMatchingPendingApplication(t *testing.T) {
	b := make([]byte, 28)
	binary.LittleEndian.PutUint32(b[:4], 1)
	r := b[4:]
	binary.LittleEndian.PutUint32(r, 3)
	a, d := testAppAddr.Addr().As4(), testPeerAddr.Addr().As4()
	copy(r[4:8], a[:])
	copy(r[12:16], d[:])
	binary.BigEndian.PutUint16(r[8:], testAppAddr.Port())
	binary.BigEndian.PutUint16(r[16:], testPeerAddr.Port())
	binary.LittleEndian.PutUint32(r[20:], 639)
	if got := pendingOwnerFromTable(b, testAppAddr, testPeerAddr, 777); got != 639 {
		t.Fatal(got)
	}
	if pendingOwnerFromTable(b, testAppAddr, testPeerAddr, 639) != 0 || pendingOwnerFromTable(b, testAppAddr, netip.AddrPortFrom(testPeerAddr.Addr(), 1111), 777) != 0 {
		t.Fatal("unrelated socket matched")
	}
	binary.LittleEndian.PutUint32(r, 5)
	if pendingOwnerFromTable(b, testAppAddr, testPeerAddr, 777) != 0 || pendingOwnerFromTable(b[:12], testAppAddr, testPeerAddr, 777) != 0 {
		t.Fatal("already-established or malformed table matched")
	}
}
