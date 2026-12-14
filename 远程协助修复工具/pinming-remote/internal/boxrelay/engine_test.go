package boxrelay

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net/netip"
	"testing"
	"time"
)

type testMesh struct {
	nodes   []*Engine
	members []Member
	now     time.Time
}

func makeMesh(t *testing.T, n int) *testMesh {
	t.Helper()
	g := &testMesh{now: time.Now().Truncate(time.Second)}
	network := fmt.Sprintf("%016x", newTicket())
	network = network[:16]
	keys := make([][]byte, n)
	for i := range n {
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = k.Bytes()
		g.members = append(g.members, Member{fmt.Sprintf("%010x", i+1), netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1)), k.PublicKey().Bytes()})
	}
	for i := range n {
		e, err := NewWithBudget(network, g.members[i].ID, keys[i], g.members, &Budget{})
		if err != nil {
			t.Fatal(err)
		}
		g.nodes = append(g.nodes, e)
	}
	return g
}
func (g *testMesh) ip(i int) netip.Addr { return g.members[i].IP }
func (g *testMesh) index(ip netip.Addr) int {
	for i, m := range g.members {
		if m.IP == ip {
			return i
		}
	}
	return -1
}

// Follow only next-hop actions. A delivered unit cannot be transmitted by
// this loop again. Recorded controls/data all traverse one real engine per hop.
func (g *testMesh) deliver(t *testing.T, from int, act Action, duplicate bool, offline int) ([]byte, []int) {
	t.Helper()
	var result []byte
	var path []int
	for len(act.Datagram) > 0 {
		j := g.index(act.To)
		if j < 0 {
			t.Fatal("unregistered destination")
		}
		path = append(path, j)
		if len(path) > 4 {
			t.Fatal("relay loop or recursive discovery")
		}
		if j == offline {
			break
		}
		actions := g.nodes[j].Receive(g.ip(from), act.Datagram, g.now)
		if duplicate && len(g.nodes[j].Receive(g.ip(from), act.Datagram, g.now)) != 0 {
			t.Fatal("duplicate replay accepted")
		}
		if len(actions) > 1 {
			t.Fatal("one input amplified")
		}
		if len(actions) == 0 {
			break
		}
		act = actions[0]
		from = j
		if len(act.Packet) > 0 {
			result = act.Packet
		}
	}
	return result, path
}
func (g *testMesh) tick(t *testing.T, healthy bool, offline int) {
	t.Helper()
	g.now = g.now.Add(time.Second)
	for _, a := range g.nodes[0].Tick(g.now) {
		if a.CheckTCP.IsValid() {
			if a.CheckTCP != netip.AddrPortFrom(g.ip(1), 443) {
				t.Fatal("unobserved service probed")
			}
			g.nodes[0].DirectResultID(a.CheckTCP, a.CheckID, healthy, g.now)
			continue
		}
		g.deliver(t, 0, a, true, offline)
	}
}
func (g *testMesh) acquire(t *testing.T, offline int) netip.Addr {
	t.Helper()
	g.nodes[0].ObserveTCP(g.ip(1), 443, g.now)
	for range 70 {
		g.tick(t, false, offline)
		if via, ok := g.nodes[0].Route(g.ip(1), g.now); ok && g.index(via) != offline {
			return via
		}
	}
	t.Fatal("no route verified")
	return netip.Addr{}
}
func tcp4(src, dst netip.Addr, sourcePort, destPort uint16, flags byte, seq, ack uint32) []byte {
	b := make([]byte, 40)
	b[0] = 0x45
	b[8] = 64
	b[9] = 6
	binary.BigEndian.PutUint16(b[2:4], uint16(len(b)))
	copy(b[12:16], src.AsSlice())
	copy(b[16:20], dst.AsSlice())
	binary.BigEndian.PutUint16(b[20:22], sourcePort)
	binary.BigEndian.PutUint16(b[22:24], destPort)
	binary.BigEndian.PutUint32(b[24:28], seq)
	binary.BigEndian.PutUint32(b[28:32], ack)
	b[32] = 0x50
	b[33] = flags
	return b
}
func TestRealFlowAndFailback(t *testing.T) {
	g := makeMesh(t, 4)
	via := g.acquire(t, -1)
	if len(g.nodes[0].Status(g.now)) != 1 || g.nodes[0].Status(g.now)[0].State != "trial" {
		t.Fatal("control echo reported as working business traffic")
	}
	existing := tcp4(g.ip(0), g.ip(1), 49999, 443, 0x18, 5075, 999)
	if _, claimed := g.nodes[0].Send(existing, g.now); claimed {
		t.Fatal("trial intercepted an already established native socket")
	}
	syn := tcp4(g.ip(0), g.ip(1), 50001, 443, 2, 123, 0)
	action, ok := g.nodes[0].Send(syn, g.now)
	if !ok || action.To != via {
		t.Fatal("trial did not send SYN")
	}
	if bytes.Contains(action.Datagram, syn) {
		t.Fatal("plaintext data on wire")
	}
	packet, path := g.deliver(t, 0, action, true, -1)
	if !bytes.Equal(packet, syn) || len(path) != 2 {
		t.Fatal("delivery or path length incorrect", path)
	}
	synack := tcp4(g.ip(1), g.ip(0), 443, 50001, 0x12, 991, 124)
	returned, ok := g.nodes[1].Send(synack, g.now)
	if !ok || returned.To != via {
		t.Fatal("return path missing")
	}
	packet, path = g.deliver(t, 1, returned, true, -1)
	if !bytes.Equal(packet, synack) || len(path) != 2 || g.nodes[0].Status(g.now)[0].State != "trial" {
		t.Fatal("real handshake failed", path)
	}
	ack := tcp4(g.ip(0), g.ip(1), 50001, 443, 0x10, 124, 999)
	g.nodes[0].Send(ack, g.now)
	if g.nodes[0].Status(g.now)[0].State != "trial" {
		t.Fatal("unmatched local ACK confirmed an unverified service")
	}
	binary.BigEndian.PutUint32(ack[28:32], 992)
	a, ok := g.nodes[0].Send(ack, g.now)
	packet, path = g.deliver(t, 0, a, true, -1)
	if !ok || !bytes.Equal(packet, ack) || len(path) != 2 || g.nodes[0].Status(g.now)[0].State != "confirmed" {
		t.Fatal("local completion of the authenticated three-way handshake was missed")
	}
	if _, claimed := g.nodes[0].Send(existing, g.now); claimed {
		t.Fatal("confirmed path incorrectly took over a different native connection")
	}
	for range 20 {
		g.tick(t, true, -1)
	}
	if _, ok = g.nodes[0].Route(g.ip(1), g.now); ok {
		t.Fatal("healthy original path did not recover")
	}
	if _, ok = g.nodes[0].Send(syn, g.now); ok {
		t.Fatal("obsolete fallback still captures service")
	}
	// The receiver's cached return leg may outlive our decision to fail back.
	// An established socket must continue to receive its already authorized
	// reply packets during this bounded transition.
	tail := tcp4(g.ip(1), g.ip(0), 443, 50001, 0x10, 992, 125)
	late, ok := g.nodes[1].Send(tail, g.now)
	if !ok {
		t.Fatal("test setup: return leg expired too early")
	}
	packet, path = g.deliver(t, 1, late, false, -1)
	if !bytes.Equal(packet, tail) || len(path) != 2 {
		t.Fatal("failback black-holed the established socket's in-flight reply")
	}
	g.now = g.now.Add(leaseTTL + time.Second)
	if _, ok := g.nodes[1].Send(tail, g.now); ok {
		t.Fatal("cached return leg outlived its lease")
	}
}

func TestHealthyNativeTrafficAndQuietPeersNeedNoSyntheticConnections(t *testing.T) {
	g := makeMesh(t, 3)
	e := g.nodes[0]
	at := time.Now()
	ip := g.ip(1)
	e.ObserveTCP(ip, 443, at)
	e.Send(tcp4(g.ip(0), ip, 50001, 443, 2, 525, 0), at)
	for s := range 180 {
		now := at.Add(time.Duration(s) * time.Second)
		e.Send(tcp4(g.ip(0), ip, 50001, 443, 0x10, 526, uint32(800+s)), now)
		if actions := e.Tick(now); len(actions) != 0 {
			t.Fatal("healthy observed native response caused an active connect")
		}
	}
	at = at.Add(250 * time.Second)
	if actions := e.Tick(at); len(actions) != 0 {
		t.Fatal("quiet native connection caused synthetic traffic")
	}
	e.ObserveTCP(ip, 443, at)
	syn := tcp4(g.ip(0), ip, 50700, 443, 2, 742, 0)
	e.Send(syn, at)
	e.Send(syn, at.Add(time.Second))
	if acts := e.Tick(at.Add(time.Second)); len(acts) == 0 || !acts[0].CheckTCP.IsValid() {
		t.Fatal("a new failed native handshake did not trigger checks")
	}
}

// Both joined networks and all 30 continuously active destinations get turns
// even while every original path and every successive candidate times out.
func TestThirtyHotTargetsShareDiscoveryAndFailback(t *testing.T) {
	g := makeMesh(t, 31)
	e := g.nodes[0]
	other, err := NewWithBudget("ffaabbccdd110022", g.members[0].ID, e.private.Bytes(), g.members, e.budget)
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		network int
		addr    netip.Addr
	}
	tries := map[key]map[netip.Addr]bool{}
	oks := map[key]int{}
	recovered := map[key]bool{}
	at := time.Now()
	for tick := range 3600 {
		now := at.Add(time.Duration(tick) * 300 * time.Millisecond)
		restored := tick >= 2600
		for n, engine := range []*Engine{e, other} {
			for i := 1; i <= 30; i++ {
				engine.ObserveTCP(g.ip(i), 443, now)
			}
			for _, a := range engine.Tick(now) {
				if a.CheckTCP.IsValid() {
					k := key{n, a.CheckTCP.Addr()}
					engine.DirectResultID(a.CheckTCP, a.CheckID, restored, now)
					if restored {
						oks[k]++
					}
				} else if a.ProbeTarget.IsValid() {
					k := key{n, a.ProbeTarget}
					if tries[k] == nil {
						tries[k] = map[netip.Addr]bool{}
					}
					tries[k][a.To] = true
				}
			}
			if restored {
				for _, s := range engine.Status(now) {
					if s.State == "direct" {
						k := key{n, s.Target.Addr()}
						if oks[k] < 2 {
							t.Fatal("premature failback", k)
						}
						recovered[k] = true
					}
				}
			}
		}
	}
	for n := range 2 {
		for i := 1; i <= 30; i++ {
			k := key{n, g.ip(i)}
			if len(tries[k]) < 2 || !recovered[k] {
				t.Errorf("queued target starved: net=%d ip=%v distinct candidates=%d native successes=%d", n, k.addr, len(tries[k]), oks[k])
			}
		}
	}
}
func TestFailedRelayRotatesAndIdleExpires(t *testing.T) {
	g := makeMesh(t, 4)
	first := g.acquire(t, -1)
	second := g.acquire(t, g.index(first))
	if first == second {
		t.Fatal("failed transit still active")
	}
	g.now = g.now.Add(4 * time.Minute)
	g.nodes[0].Tick(g.now)
	if _, ok := g.nodes[0].Route(g.ip(1), g.now); ok {
		t.Fatal("expired orphan route")
	}
}
func TestNetworkAuthorityTamperingAndRevocation(t *testing.T) {
	g := makeMesh(t, 3)
	g.acquire(t, -1)
	syn := tcp4(g.ip(0), g.ip(1), 50001, 443, 2, 1000, 0)
	a, ok := g.nodes[0].Send(syn, g.now)
	if !ok {
		t.Fatal("send")
	}
	if out := g.nodes[2].Receive(g.ip(1), a.Datagram, g.now); len(out) != 0 {
		t.Fatal("wrong neighbor accepted")
	}
	b := bytes.Clone(a.Datagram)
	b[len(b)-1] ^= 1
	if out := g.nodes[2].Receive(g.ip(0), b, g.now); len(out) != 0 {
		t.Fatal("tamper accepted")
	}
	step := g.nodes[2].Receive(g.ip(0), a.Datagram, g.now)
	if len(step) != 1 {
		t.Fatal("valid transit missing")
	}
	h := parseEdge(step[0].Datagram)
	inn, ok := open(g.nodes[1].byIP[g.ip(2)].keys.hopIn, h, &replayGuard{}, g.now, step[0].Datagram[headerSize:])
	if !ok {
		t.Fatal("test setup")
	}
	// Transit can authenticate its hop after modifying bytes, but only the two
	// endpoints know the inner key.
	inn[len(inn)-1] ^= 1
	tampered := g.nodes[2].wrap(h, h.dst, inn, g.now)
	if out := g.nodes[1].Receive(g.ip(2), tampered.Datagram, g.now); len(out) != 0 {
		t.Fatal("transit forged inner payload")
	}
	if _, ok = g.nodes[0].Send(tcp4(g.ip(0), g.ip(1), 50100, 22, 2, 1, 0), g.now); ok {
		t.Fatal("unrelated service captured")
	}
	if _, ok = g.nodes[0].Send(tcp4(g.ip(2), g.ip(1), 50100, 443, 2, 1, 0), g.now); ok {
		t.Fatal("spoofed source sent")
	}
	if err := g.nodes[1].UpdateMembers(g.members[:2]); err != nil {
		t.Fatal(err)
	}
	if out := g.nodes[1].Receive(g.ip(2), step[0].Datagram, g.now); len(out) != 0 {
		t.Fatal("revoked relay accepted")
	}
}
func TestHealthyIdleAndTokenBucket(t *testing.T) {
	g := makeMesh(t, 30)
	for range 50 {
		if len(g.nodes[0].Tick(g.now)) != 0 {
			t.Fatal("idle roster polled all peers")
		}
		g.now = g.now.Add(time.Second)
	}
	for i := 1; i < 30; i++ {
		g.nodes[0].ObserveTCP(g.ip(i), 443, g.now)
	}
	calls := 0
	for range 4 {
		for _, a := range g.nodes[0].Tick(g.now) {
			if len(a.Datagram) > 0 {
				t.Fatal("healthy discovery broadcast")
			}
			calls++
			g.nodes[0].DirectResultID(a.CheckTCP, a.CheckID, true, g.now)
		}
	}
	if calls > 3 {
		t.Fatalf("burst %d", calls)
	}
	var q quota
	for range 12 {
		if !q.allow(probe, 170, g.now, 1) {
			t.Fatal("control burst")
		}
	}
	if q.allow(probe, 170, g.now, 1) {
		t.Fatal("unbounded control rate")
	}
	win := replayWindow{}
	for _, s := range []uint64{2, 1, 65, 64} {
		if !win.accept(s) {
			t.Fatal("fresh out-of-order seq rejected")
		}
	}
	for _, s := range []uint64{0, 1, 64, 65} {
		if win.accept(s) {
			t.Fatal("replay accepted")
		}
	}
}

// Exercise two memberships on each of 30 simulated physical computers.
// Both interfaces share that host's budget. Count every originated TCP
// check and UDP datagram, including forwarding and ACKs on the return leg.
func TestHostBoundIncludesRelayedControlAndReplies(t *testing.T) {
	const count = 30
	g := makeMesh(t, count)
	second := make([]*Engine, count)
	for i, e := range g.nodes {
		var err error
		second[i], err = NewWithBudget("ffeeddccbbaa0099", g.members[i].ID, e.private.Bytes(), g.members, e.budget)
		if err != nil {
			t.Fatal(err)
		}
	}
	nets := [][]*Engine{g.nodes, second}
	now := time.Now()
	for _, members := range nets {
		for i, e := range members {
			e.ObserveTCP(g.ip((i+1)%count), 443, now)
		}
	}
	emitted := make([]int, count)
	type event struct {
		network, from int
		a             Action
	}
	replies, transit := 0, 0
	for tick := 0; tick < 160; tick++ {
		at := now.Add(time.Duration(tick) * time.Second)
		batch := make([]int, count)
		var events []event
		for n, members := range nets {
			for i, e := range members {
				for _, a := range e.Tick(at) {
					if a.CheckTCP.IsValid() {
						batch[i]++
						e.DirectResultID(a.CheckTCP, a.CheckID, false, at)
						continue
					}
					events = append(events, event{n, i, a})
				}
			}
		}
		for len(events) > 0 {
			x := events[0]
			events = events[1:]
			batch[x.from]++
			if x.a.Datagram[0] == reply {
				replies++
			}
			recv := g.index(x.a.To)
			if recv < 0 {
				t.Fatal("unregistered hop")
			}
			actions := nets[x.network][recv].Receive(g.ip(x.from), x.a.Datagram, at)
			if len(actions) > 1 {
				t.Fatal("control fan-out")
			}
			for _, a := range actions {
				if parseEdge(a.Datagram).via == nets[x.network][recv].self {
					transit++
				}
				events = append(events, event{x.network, recv, a})
			}
		}
		for i, num := range batch {
			emitted[i] += num
			if num > 2 || emitted[i] > tick+2 {
				t.Fatalf("host %d over budget at %d: batch %d total %d", i, tick, num, emitted[i])
			}
		}
	}
	if replies == 0 || transit == 0 {
		t.Fatalf("missing actual return or forwarding traffic: %d/%d", replies, transit)
	}
}

func TestTransitSessionAdmission(t *testing.T) {
	now := time.Now()
	var v transitBudget
	for i := byte(1); i <= 5; i++ {
		h := edge{probe, nodeID{i}, nodeID{42}, nodeID{55}}
		got := v.admit("network", h, 170, now)
		if got != (i < 5) {
			t.Fatalf("session slot %d: %v", i, got)
		}
		if !got {
			continue
		}
		h.kind = data
		if v.admit("network", h, 170, now) {
			t.Fatal("unacknowledged session forwarded data")
		}
		h.kind = reply
		h.src, h.dst = h.dst, h.src
		if !v.admit("network", h, 170, now) {
			t.Fatal("valid return handshake rejected")
		}
		h.kind = data
		if !v.admit("network", h, 170, now) {
			t.Fatal("authenticated session denied")
		}
	}
	h := edge{probe, nodeID{6}, nodeID{42}, nodeID{55}}
	if !v.admit("other network", h, 170, now.Add(leaseTTL+time.Second)) {
		t.Fatal("stale reservation leaked")
	}
}
