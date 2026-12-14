package boxrelay

import (
	"bytes"
	"crypto/ecdh"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxMembers       = 512
	maxActiveTargets = 32
	leaseTTL         = 45 * time.Second
	activityTTL      = 2 * time.Minute
	probeTimeout     = 4 * time.Second
	trialTTL         = 18 * time.Second
)

// Exactly one outcome is populated. Datagram must be unicasted to To:Port
// outside the XTBox capture path. Packet is inbound data for this host only.
// CheckTCP requests a bypassed native TCP connect to a recently observed service.
type Action struct {
	To               netip.Addr
	Datagram, Packet []byte
	CheckTCP         netip.AddrPort
	CheckID          uint64
	ProbeTarget      netip.Addr // set only on a new, unverified transit attempt
}
type Status struct {
	Target     netip.AddrPort
	Via        netip.Addr
	PendingVia netip.Addr // pending candidate; refreshes of a selected path are excluded
	State      string
}
type lease struct {
	local, remote ticket
	until         time.Time
	inboundPort   uint16
}
type tcpAttempt struct {
	local, remote uint16
	via           nodeID // retain the authenticated return leg up to its original lease
	seq           uint32
	ack           uint32 // peer sequence + 1 from its authenticated SYN-ACK
	replied       bool
}
type nativeFlow struct {
	port        uint16
	seq, ack    uint32
	established bool
}
type returnFlow struct {
	via           nodeID
	local, remote uint16
	protocol      uint8
	until         time.Time
}
type path struct {
	port                                                                  uint16
	observed, nextCheck, checkAt, nextProbe, probeAt, start, lastVerified time.Time
	checkID                                                               uint64
	fails, success, cursor                                                int
	misses                                                                int
	via, pendingVia                                                       nodeID
	retiredVia                                                            nodeID
	retiredUntil                                                          time.Time
	pending                                                               ticket
	confirmed, outage                                                     bool
	preferCheck                                                           bool
	native                                                                nativeFlow
	synWaiting                                                            time.Time
	syns                                                                  [8]tcpAttempt
	synCursor                                                             int
}
type peerState struct {
	id nodeID
	Member
	keys         pairKeys
	outer, inner replayGuard
	limits       quota
	outbound     quota
	leases       map[nodeID]lease
	returns      [16]returnFlow
	recent       int
	path         path
}

type Engine struct {
	mu        sync.Mutex
	network   string
	self      nodeID
	ip        netip.Addr
	private   *ecdh.PrivateKey
	boot      ticket
	next      uint64
	peers     map[nodeID]*peerState
	byIP      map[netip.Addr]*peerState
	ordered   []nodeID
	cursor    int
	discovery bucket
	local     quota
	budget    *Budget
}

func New(network, self string, private []byte, members []Member) (*Engine, error) {
	return NewWithBudget(network, self, private, members, &defaultBudget)
}

func NewWithBudget(network, self string, private []byte, members []Member, budget *Budget) (*Engine, error) {
	if budget == nil {
		return nil, errors.New("missing relay budget")
	}
	netID, err := hex.DecodeString(network)
	if err != nil || len(netID) != 8 {
		return nil, errors.New("invalid network ID")
	}
	id, err := readID(self)
	if err != nil {
		return nil, err
	}
	key, err := ecdh.X25519().NewPrivateKey(private)
	if err != nil {
		return nil, err
	}
	budget.start(time.Now())
	e := &Engine{network: strings.ToLower(network), self: id, private: key, boot: newTicket(), budget: budget}
	if err := e.UpdateMembers(members); err != nil {
		return nil, err
	}
	return e, nil
}

// The caller supplies an authoritative, policy-permitted complete snapshot.
// Removed/rekeyed members immediately lose their paths, leases and replay state.
func (e *Engine) UpdateMembers(members []Member) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(members) > maxMembers {
		return errors.New("relay membership too large")
	}
	seenID := make(map[nodeID]bool)
	seenIP := make(map[netip.Addr]bool)
	seenKey := make(map[string]bool)
	peers := make(map[nodeID]*peerState)
	byIP := make(map[netip.Addr]*peerState)
	order := make([]nodeID, 0, len(members))
	var ownIP netip.Addr
	for _, m := range members {
		id, err := readID(m.ID)
		if err != nil {
			return err
		}
		if !m.IP.Is4() || !m.IP.IsGlobalUnicast() || len(m.PublicKey) != 32 || seenID[id] || seenIP[m.IP] || seenKey[string(m.PublicKey)] {
			return errors.New("invalid or ambiguous relay member")
		}
		seenID[id] = true
		seenIP[m.IP] = true
		seenKey[string(m.PublicKey)] = true
		if id == e.self {
			if !bytes.Equal(m.PublicKey, e.private.PublicKey().Bytes()) {
				return errors.New("local relay identity does not match roster")
			}
			ownIP = m.IP
			continue
		}
		p := e.peers[id]
		if p == nil || p.IP != m.IP || !bytes.Equal(p.PublicKey, m.PublicKey) {
			keys, err := derive(e.private, e.network, e.self, id, m.PublicKey)
			if err != nil {
				return err
			}
			m.PublicKey = bytes.Clone(m.PublicKey)
			p = &peerState{id: id, Member: m, keys: keys, leases: map[nodeID]lease{}}
		}
		peers[id] = p
		byIP[p.IP] = p
		order = append(order, id)
	}
	if !ownIP.IsValid() {
		return errors.New("local member missing from relay roster")
	}
	for _, p := range peers {
		for via := range p.leases {
			if peers[via] == nil || peers[via] != e.peers[via] || ownIP != e.ip {
				delete(p.leases, via)
			}
		}
		if _, ok := p.leases[p.path.via]; !ok {
			p.path.via = nodeID{}
			p.path.confirmed = false
		}
	}
	sort.Slice(order, func(i, j int) bool { return bytes.Compare(order[i][:], order[j][:]) < 0 })
	e.peers, e.byIP, e.ordered, e.ip = peers, byIP, order, ownIP
	return nil
}

func (e *Engine) sequence() uint64 { e.next++; return e.next }
func (e *Engine) wrap(h edge, hop nodeID, inner []byte, now time.Time) Action {
	p := e.peers[hop]
	return Action{To: p.IP, Datagram: append(h.bytes(), seal(p.keys.hopOut, h, e.boot, e.sequence(), now, inner)...)}
}
func (e *Engine) sendTo(h edge, payload []byte, now time.Time) Action {
	hop := h.via
	if hop == (nodeID{}) {
		hop = h.dst
	}
	return e.wrap(h, hop, seal(e.peers[h.dst].keys.endOut, h, e.boot, e.sequence(), now, payload), now)
}

func (e *Engine) grant(p *peerState, via nodeID, now time.Time) (lease, bool) {
	l, ok := p.leases[via]
	if ok && now.Before(l.until) {
		l.until = now.Add(leaseTTL)
		p.leases[via] = l
		return l, true
	}
	for k, entry := range p.leases {
		if !now.Before(entry.until) {
			delete(p.leases, k)
		}
	}
	if len(p.leases) >= 8 {
		return lease{}, false
	}
	l = lease{local: newTicket(), until: now.Add(leaseTTL)}
	p.leases[via] = l
	return l, true
}

func checkMessage(challenge, token ticket, port uint16) []byte {
	b := make([]byte, 34)
	copy(b, challenge[:])
	copy(b[16:], token[:])
	binary.BigEndian.PutUint16(b[32:], port)
	return b
}

// Receive accepts only the immediate member IP on this engine's overlay
// interface. Even under stale/contradictory rosters no receive path can emit
// a second intermediate hop; the final endpoint only injects locally.
func (e *Engine) Receive(from netip.Addr, b []byte, now time.Time) []Action {
	e.mu.Lock()
	defer e.mu.Unlock()
	sender := e.byIP[from]
	if sender == nil || len(b) < headerSize+60 || len(b) > MaxDatagram {
		return nil
	}
	h := parseEdge(b)
	if h.kind < probe || h.kind > data || h.src == h.dst || h.via == h.src || h.via == h.dst || h.via == (nodeID{}) {
		return nil
	}
	if h.kind != data && len(b) != headerSize+2*60+34 {
		return nil
	}
	if h.via == e.self {
		if sender.id != h.src || e.peers[h.dst] == nil {
			return nil
		}
	} else if h.dst != e.self || sender.id != h.via || e.peers[h.src] == nil {
		return nil
	}
	// Cheap packet/byte limits apply before crypto, including invalid datagrams.
	if !e.local.allow(h.kind, len(b), now, 4) || !sender.limits.allow(h.kind, len(b), now, 1) {
		return nil
	}
	inner, ok := open(sender.keys.hopIn, h, &sender.outer, now, b[headerSize:])
	if !ok {
		return nil
	}
	if h.via == e.self {
		if h.kind != data && !e.budget.allowCheck(now) {
			return nil
		}
		if !e.budget.transit.admit(e.network, h, len(b), now) {
			return nil
		}
		return []Action{e.wrap(h, h.dst, inner, now)}
	}
	p := e.peers[h.src]
	payload, ok := open(p.keys.endIn, h, &p.inner, now, inner)
	if !ok {
		return nil
	}
	if h.kind == data {
		return e.deliver(p, h.via, payload, now)
	}
	if len(payload) != 34 {
		return nil
	}
	nonce := ticket(payload[:16])
	remote := ticket(payload[16:32])
	port := binary.BigEndian.Uint16(payload[32:])
	if port == 0 || port == Port || nonce == (ticket{}) || remote == (ticket{}) {
		return nil
	}
	q := &p.path
	if h.kind == reply && (q.port != port || q.pendingVia != h.via || q.pending != nonce || now.Sub(q.probeAt) > probeTimeout) {
		return nil
	}
	if h.kind == probe && !e.budget.allowCheck(now) {
		return nil
	}
	l, ok := e.grant(p, h.via, now)
	if !ok {
		return nil
	}
	l.remote = remote
	if h.kind == probe {
		l.inboundPort = port
	}
	p.leases[h.via] = l
	if h.kind == probe {
		return []Action{e.sendTo(edge{reply, e.self, p.id, h.via}, checkMessage(nonce, l.local, port), now)}
	}
	q.pending = ticket{}
	q.pendingVia = nodeID{}
	q.misses = 0
	if q.via != h.via {
		q.via = h.via
		q.confirmed = false
		q.native = nativeFlow{}
		q.start = now
		q.syns = [8]tcpAttempt{}
		q.synWaiting = time.Time{}
	}
	q.nextProbe = now.Add(12 * time.Second)
	return nil
}

func (e *Engine) deliver(p *peerState, via nodeID, payload []byte, now time.Time) []Action {
	l := p.leases[via]
	if len(payload) < 16 || !now.Before(l.until) || !bytes.Equal(l.local[:], payload[:16]) {
		return nil
	}
	raw := payload[16:]
	src, dst, ok := packetAddresses(raw)
	if !ok || dst != e.ip || src != p.IP {
		return nil
	}
	protocol, local, remote := flow(raw, false)
	if protocol != 6 {
		return nil
	}
	allowed := false
	if local == l.inboundPort && local != 0 {
		i := -1
		for k, f := range p.returns {
			if f.protocol == protocol && f.local == local && f.remote == remote && now.Before(f.until) {
				i = k
				break
			}
		}
		if i < 0 && raw[33]&0x17 == 0x02 {
			i = p.recent
			p.recent = (i + 1) % len(p.returns)
		}
		if i >= 0 {
			p.returns[i] = returnFlow{via, local, remote, protocol, now.Add(leaseTTL)}
			allowed = true
		}
	}
	returnLeg := p.path.via == via || (p.path.retiredVia == via && now.Before(p.path.retiredUntil))
	if remote == p.path.port && returnLeg {
		for i := range p.path.syns {
			s := &p.path.syns[i]
			if s.via == via && s.local == local && s.remote == remote && s.local != 0 {
				allowed = true
				if raw[33]&0x17 == 0x12 && binary.BigEndian.Uint32(raw[28:32]) == s.seq+1 {
					s.replied = true
					s.ack = binary.BigEndian.Uint32(raw[24:28]) + 1
				}
				break
			}
		}
	}
	if !allowed {
		return nil
	}
	return []Action{{Packet: raw}}
}

func flow(p []byte, out bool) (protocol uint8, local, remote uint16) {
	protocol = p[9]
	if protocol == 1 {
		return protocol, binary.BigEndian.Uint16(p[24:26]), 0
	}
	src, dst := binary.BigEndian.Uint16(p[20:22]), binary.BigEndian.Uint16(p[22:24])
	if out {
		return protocol, src, dst
	}
	return protocol, dst, src
}

func (e *Engine) Send(raw []byte, now time.Time) (Action, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	src, dst, ok := packetAddresses(raw)
	p := e.byIP[dst]
	if !ok || p == nil || src != e.ip {
		return Action{}, false
	}
	protocol, local, remote := flow(raw, true)
	if protocol == 6 && p.path.port != 0 && remote == p.path.port {
		p.path.observed = now
	}
	via := p.path.via
	outgoing := via != (nodeID{}) && now.Before(p.leases[via].until) && protocol == 6 && remote == p.path.port
	if outgoing && raw[33]&0x17 != 0x02 {
		// An existing native TCP flow has no destination-side relay handshake.
		// Leave it native until the application starts a new connection.
		outgoing = false
		for _, s := range p.path.syns {
			if s.via == via && s.local == local && s.remote == remote {
				outgoing = true
				break
			}
		}
	}
	if !outgoing {
		via = nodeID{}
		for _, f := range p.returns {
			if f.protocol == protocol && f.local == local && f.remote == remote && now.Before(f.until) {
				via = f.via
				break
			}
		}
	}
	l := p.leases[via]
	if e.peers[via] == nil || !now.Before(l.until) || l.remote == (ticket{}) {
		if protocol == 6 && remote == p.path.port && !p.path.outage && p.path.via == (nodeID{}) {
			p.path.observeNative(raw, local, now)
		}
		return Action{}, false
	}
	if !p.outbound.allow(data, len(raw)+152, now, 1) || !e.budget.allowOutgoing(len(raw)+152, now) {
		return Action{}, false
	}
	if outgoing && raw[33]&0x17 == 0x02 {
		q := &p.path
		attempt := tcpAttempt{local: local, remote: remote, via: via, seq: binary.BigEndian.Uint32(raw[24:28])}
		i := q.synCursor
		for k, old := range q.syns {
			if old.local == local && old.remote == remote {
				i = k
				break
			}
		}
		q.syns[i] = attempt
		q.synCursor = (i + 1) % len(q.syns)
		if q.synWaiting.IsZero() {
			q.synWaiting = now
		}
	} else if outgoing && raw[33]&0x17 == 0x10 {
		// The socket stack produced this ACK only after actually receiving the
		// relayed SYN-ACK. A failed inbound injection cannot confirm a path.
		for i := range p.path.syns {
			s := &p.path.syns[i]
			if s.replied && s.local == local && s.remote == remote && binary.BigEndian.Uint32(raw[24:28]) == s.seq+1 && binary.BigEndian.Uint32(raw[28:32]) == s.ack {
				s.replied = false
				p.path.confirmed = true
				p.path.lastVerified = now
				p.path.synWaiting = time.Time{}
				break
			}
		}
	}
	payload := make([]byte, 16, len(raw)+16)
	copy(payload, l.remote[:])
	payload = append(payload, raw...)
	return e.sendTo(edge{data, e.self, p.id, via}, payload, now), true
}
