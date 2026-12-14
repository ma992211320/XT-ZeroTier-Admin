package boxrelay

import (
	"encoding/binary"
	"net/netip"
	"time"
)

const healthyInterval = time.Minute

// The outbound third handshake segment proves that this local socket saw a
// native SYN-ACK. Later advances in its ACK number prove new peer bytes arrived.
// Never use this observation to fail back an active or unresolved relay.
func (q *path) observeNative(raw []byte, port uint16, now time.Time) {
	seq := binary.BigEndian.Uint32(raw[24:28])
	ack := binary.BigEndian.Uint32(raw[28:32])
	switch raw[33] & 0x17 {
	case 0x02:
		if q.native.port == port && q.native.seq == seq && !q.native.established {
			if q.nextCheck.After(now) {
				q.nextCheck = now
			}
			return
		}
		q.native = nativeFlow{port: port, seq: seq}
		if q.success == 0 && q.fails == 0 && q.nextCheck.IsZero() {
			q.nextCheck = now.Add(time.Second)
		}
	case 0x10:
		f := &q.native
		if f.port != port || (!f.established && seq != f.seq+1) || (f.established && int32(ack-f.ack) <= 0) {
			return
		}
		f.established = true
		f.ack = ack
		q.fails, q.success, q.checkID = 0, 2, 0
		q.nextCheck = now.Add(healthyInterval)
	}
}

// Observe only refreshes an already known target. New discovery requires a
// real TCP service port observed locally; membership alone generates no probes.
func (e *Engine) Observe(target netip.Addr, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.byIP[target]; p != nil && p.path.port != 0 {
		p.path.observed = now
	}
}

func (e *Engine) ObserveTCP(target netip.Addr, port uint16, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.byIP[target]
	if p == nil || port == 0 || port == Port {
		return
	}
	q := &p.path
	if q.port != port {
		// One active service per pair. Do not let a second service overwrite
		// an in-flight route or reuse its health signal for a different port.
		if q.port != 0 && now.Sub(q.observed) < activityTTL {
			return
		}
		count := 0
		for _, other := range e.peers {
			if other.path.port != 0 && now.Sub(other.path.observed) < activityTTL {
				count++
			}
		}
		if count >= maxActiveTargets {
			return
		}
		seed := binary.BigEndian.Uint32(e.boot[:4]) ^ binary.BigEndian.Uint32(p.id[1:])
		*q = path{port: port, cursor: int(seed % uint32(len(e.peers)))}
	}
	q.observed = now
}

// Complete exactly one bypassed connect. The ID prevents a delayed result
// from another attempt, network generation or service deciding a route.
func (e *Engine) DirectResultID(target netip.AddrPort, id uint64, ok bool, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.byIP[target.Addr()]
	if p == nil || p.path.port != target.Port() || id == 0 || id != p.path.checkID || now.Sub(p.path.checkAt) > probeTimeout {
		return
	}
	e.directResult(p, ok, now)
}

// DirectResult may be used by a synchronous adapter which completes each
// CheckTCP before Tick is called again; asynchronous callers use DirectResultID.
func (e *Engine) DirectResult(target netip.AddrPort, ok bool, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.byIP[target.Addr()]
	if p != nil && p.path.port == target.Port() && p.path.checkID != 0 && now.Sub(p.path.checkAt) <= probeTimeout {
		e.directResult(p, ok, now)
	}
}

func (e *Engine) directResult(p *peerState, ok bool, now time.Time) {
	q := &p.path
	q.checkID = 0
	if ok {
		q.success = min(2, q.success+1)
		q.fails = 0
		if q.success >= 2 {
			q.outage = false
			if q.via != (nodeID{}) {
				q.retiredVia = q.via
				q.retiredUntil = p.leases[q.via].until
			}
			q.via = nodeID{}
			q.pendingVia = nodeID{}
			q.pending = ticket{}
			q.confirmed = false
			q.misses = 0
			q.nextCheck = now.Add(healthyInterval)
			return
		}
	} else {
		q.success = 0
		q.fails = min(q.fails+1, 12)
		if q.fails >= 3 {
			q.outage = true
		}
	}
	q.nextCheck = now.Add(2*time.Second + time.Duration(p.id[4])*time.Millisecond)
	if !ok && q.fails >= 3 {
		q.nextCheck = now.Add(time.Duration(min(q.fails*2, 24))*time.Second + time.Duration(p.id[4])*time.Millisecond)
	}
	if q.via != (nodeID{}) && !ok {
		q.nextCheck = now.Add(8 * time.Second)
	}
}

// Dynamic candidates come from a bounded, per-origin rotated list of verified
// identities. One outstanding candidate per active pair, never broadcast.
func (e *Engine) nextCandidate(p *peerState) nodeID {
	for range e.ordered {
		id := e.ordered[p.path.cursor%len(e.ordered)]
		p.path.cursor = (p.path.cursor + 1) % len(e.ordered)
		if id != p.id {
			return id
		}
	}
	return nodeID{}
}

func (e *Engine) Tick(now time.Time) []Action {
	e.mu.Lock()
	defer e.mu.Unlock()
	var actions []Action
	start := e.cursor
	for i := range e.ordered {
		pos := (start + i) % len(e.ordered)
		p := e.peers[e.ordered[pos]]
		before := len(actions)
		q := &p.path
		if q.port == 0 {
			continue
		}
		if now.Sub(q.observed) >= activityTTL {
			p.path = path{}
			continue
		}
		if q.checkID != 0 && now.Sub(q.checkAt) > probeTimeout {
			// Overload/stalled adapter is not evidence the network is down.
			q.checkID = 0
			q.nextCheck = now.Add(2 * time.Second)
		}
		if q.pendingVia != (nodeID{}) && now.Sub(q.probeAt) >= probeTimeout {
			if q.via == q.pendingVia {
				q.via = nodeID{}
				q.confirmed = false
			}
			q.pendingVia = nodeID{}
			q.pending = ticket{}
			q.misses = min(q.misses+1, 5)
			backoff := time.Duration(1<<q.misses) * time.Second
			jitter := time.Duration(uint16(e.boot[0])^uint16(p.id[3])) * backoff / 512
			q.nextProbe = now.Add(backoff + jitter)
		}
		if q.via != (nodeID{}) && (!now.Before(p.leases[q.via].until) || (!q.confirmed && now.Sub(q.start) >= trialTTL) || (!q.synWaiting.IsZero() && now.Sub(q.synWaiting) >= trialTTL)) {
			q.via = nodeID{}
			q.confirmed = false
			q.pendingVia = nodeID{}
			q.pending = ticket{}
			q.nextProbe = now.Add(2 * time.Second)
		}
		silentHealthy := !q.outage && q.success >= 2 && now.Sub(q.observed) >= 20*time.Second
		checkDue := !silentHealthy && q.checkID == 0 && !now.Before(q.nextCheck)
		if q.outage && q.pendingVia == (nodeID{}) && !now.Before(q.nextProbe) && !(q.preferCheck && checkDue) && len(e.peers) > 1 && e.discovery.take(now, 1, 3, 3) && e.budget.allowOrigin(e.network, now) {
			via := q.via
			if via == (nodeID{}) {
				via = e.nextCandidate(p)
			}
			if via != (nodeID{}) {
				if l, ok := e.grant(p, via, now); ok {
					q.pending = newTicket()
					q.pendingVia = via
					q.probeAt = now
					action := e.sendTo(edge{probe, e.self, p.id, via}, checkMessage(q.pending, l.local, q.port), now)
					if q.via == (nodeID{}) {
						action.ProbeTarget = p.IP
					}
					actions = append(actions, action)
					q.preferCheck = true
				}
			}
		}
		if checkDue && e.discovery.take(now, 1, 3, 3) && e.budget.allowOrigin(e.network, now) {
			q.checkID = e.sequence()
			q.checkAt = now
			actions = append(actions, Action{CheckTCP: netip.AddrPortFrom(p.IP, q.port), CheckID: q.checkID})
			q.preferCheck = false
		}
		if len(actions) > before {
			e.cursor = (pos + 1) % len(e.ordered)
		}
		if len(actions) >= 3 {
			break
		}
	}
	return actions
}

func (e *Engine) Route(ip netip.Addr, now time.Time) (netip.Addr, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.byIP[ip]; p != nil {
		if via := e.peers[p.path.via]; via != nil && now.Before(p.leases[via.id].until) {
			return via.IP, true
		}
		// Receiver side of an active flow needs an outbound capture path for
		// the return packets as soon as the first relayed SYN is delivered.
		for _, f := range p.returns {
			if via := e.peers[f.via]; via != nil && now.Before(f.until) && now.Before(p.leases[via.id].until) {
				return via.IP, true
			}
		}
	}
	return netip.Addr{}, false
}

func (e *Engine) Status(now time.Time) []Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	var rows []Status
	for _, id := range e.ordered {
		p := e.peers[id]
		q := &p.path
		if q.port == 0 || now.Sub(q.observed) >= activityTTL {
			continue
		}
		r := Status{Target: netip.AddrPortFrom(p.IP, q.port), State: "direct"}
		if pending := e.peers[q.pendingVia]; pending != nil && q.via != q.pendingVia {
			r.PendingVia = pending.IP
		}
		if q.outage {
			r.State = "searching"
		}
		if via := e.peers[q.via]; via != nil && now.Before(p.leases[via.id].until) {
			r.Via = via.IP
			r.State = "trial"
			if q.confirmed {
				r.State = "confirmed"
			}
		}
		rows = append(rows, r)
	}
	return rows
}
