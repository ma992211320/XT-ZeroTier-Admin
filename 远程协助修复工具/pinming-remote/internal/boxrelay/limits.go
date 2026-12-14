package boxrelay

import (
	"sync"
	"time"
)

type bucket struct {
	credit float64
	at     time.Time
}

func (b *bucket) take(now time.Time, amount, perSecond, burst int) bool {
	if b.at.IsZero() {
		b.at = now
		b.credit = float64(burst)
	}
	if now.After(b.at) {
		b.credit = min(float64(burst), b.credit+now.Sub(b.at).Seconds()*float64(perSecond))
		b.at = now
	}
	if b.credit < float64(amount) {
		return false
	}
	b.credit -= float64(amount)
	return true
}

type quota struct{ control, packets, bytes bucket }

type hostBudget struct {
	mu      sync.Mutex
	out     quota
	checks  bucket
	origins map[string]originWait
	order   uint64
}
type originWait struct {
	order uint64
	seen  time.Time
}

// The service passes this shared budget to every joined network. Isolated
// callers can represent distinct physical hosts with NewWithBudget.
type Budget struct {
	hostBudget
	transit transitBudget
}

var defaultBudget Budget

func (b *Budget) start(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.checks.at.IsZero() {
		b.checks.at = now
	}
}
func (b *Budget) allowCheck(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.allowCheckLocked(now)
}

// A permanently busy network cannot take every freshly earned device token.
// Only networks currently attempting discovery enter this bounded fair queue.
func (b *Budget) allowOrigin(network string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.origins == nil {
		b.origins = make(map[string]originWait)
	}
	for id, w := range b.origins {
		if now.Sub(w.seen) > 2*time.Second {
			delete(b.origins, id)
		}
	}
	w, queued := b.origins[network]
	if !queued {
		if len(b.origins) >= 64 {
			return false
		}
		b.order++
		w.order = b.order
	}
	w.seen = now
	b.origins[network] = w
	for _, other := range b.origins {
		if other.order < w.order {
			return false
		}
	}
	if !b.allowCheckLocked(now) {
		return false
	}
	delete(b.origins, network)
	return true
}
func (b *Budget) allowCheckLocked(now time.Time) bool {
	// Cold start empty: restarting or rejoining networks cannot repeatedly
	// mint a probing burst. A whole device earns one check per second.
	if b.checks.at.IsZero() {
		b.checks.at = now
	}
	return b.checks.take(now, 1, 1, 2)
}
func (b *Budget) allowOutgoing(size int, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.out.allow(data, size, now, 4)
}

func (q *quota) allow(kind byte, size int, now time.Time, scale int) bool {
	if kind != data {
		return q.control.take(now, 1, 8*scale, 12*scale)
	}
	return q.packets.take(now, 1, 256*scale, 64*scale) && q.bytes.take(now, size, 128*1024*scale, 32*1024*scale)
}

type circuit struct {
	network        string
	low, high, via nodeID
}
type reservation struct {
	origin nodeID
	ready  bool
	until  time.Time
}

// Shared by all networks on this box. A control reply must traverse the
// same transit from the other end before any data is eligible. No pending
// packet queue, unbounded streams or per-datagram goroutines.
type transitBudget struct {
	mu sync.Mutex
	quota
	slots map[circuit]reservation
}

func (t *transitBudget) admit(network string, h edge, size int, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.quota.allow(h.kind, size, now, 4) {
		return false
	}
	if t.slots == nil {
		t.slots = make(map[circuit]reservation)
	}
	a, b := h.src, h.dst
	if string(a[:]) > string(b[:]) {
		a, b = b, a
	}
	k := circuit{network, a, b, h.via}
	slot, ok := t.slots[k]
	if ok && !now.Before(slot.until) {
		delete(t.slots, k)
		ok = false
	}
	switch h.kind {
	case probe:
		if ok {
			return true
		}
		count := 0
		for id, s := range t.slots {
			if !now.Before(s.until) {
				delete(t.slots, id)
				continue
			}
			if s.origin == h.src {
				count++
			}
		}
		if len(t.slots) >= 4 || count >= 2 {
			return false
		}
		t.slots[k] = reservation{origin: h.src, until: now.Add(probeTimeout)}
		return true
	case reply:
		if !ok || (!slot.ready && slot.origin != h.dst) {
			return false
		}
		slot.ready = true
		slot.until = now.Add(leaseTTL)
		t.slots[k] = slot
		return true
	case data:
		return ok && slot.ready
	}
	return false
}
