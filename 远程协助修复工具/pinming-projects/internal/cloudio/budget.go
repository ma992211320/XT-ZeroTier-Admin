// Package cloudio paces background project and scan mirrors against a shared budget.
package cloudio

import (
	"context"
	"io"
	"sync"
	"time"
)

const (
	idleBytesPerSecond = 64 << 20
	busyBytesPerSecond = 2 << 20
	quantum            = 64 << 10
	quietPeriod        = 2 * time.Second
)

type Budget struct {
	mu         sync.Mutex
	foreground int
	lastDone   time.Time
	opens      int
	openedDone chan struct{}
	next       time.Time
}

// Directory opens get an exclusive turn over background I/O. Long-running
// interactive transfers lower the shared rate but still allow synchronization.
func (b *Budget) BeginForeground() func() { return b.begin(true) }
func (b *Budget) BeginTransfer() func()   { return b.begin(false) }
func (b *Budget) begin(open bool) func() {
	b.mu.Lock()
	b.foreground++
	if open {
		if b.opens == 0 {
			b.openedDone = make(chan struct{})
		}
		b.opens++
	}
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.foreground--
		if open {
			b.opens--
			if b.opens == 0 {
				close(b.openedDone)
				b.openedDone = nil
			}
		}
		b.lastDone = time.Now()
		b.mu.Unlock()
	}
}

// Yield releases background workers while an interactive directory is opening.
// It never holds the lock used to register or finish a request while waiting.
func Yield(ctx context.Context) error {
	b, _ := ctx.Value(budgetKey{}).(*Budget)
	if b == nil {
		return ctx.Err()
	}
	for {
		b.mu.Lock()
		ch := b.openedDone
		b.mu.Unlock()
		if ch == nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

type budgetKey struct{}

func WithBudget(ctx context.Context, b *Budget) context.Context {
	if b == nil {
		return ctx
	}
	return context.WithValue(ctx, budgetKey{}, b)
}

func (b *Budget) reserve(n int, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	rate := int64(idleBytesPerSecond)
	if b.foreground > 0 || now.Sub(b.lastDone) < quietPeriod {
		rate = busyBytesPerSecond
	}
	// Metadata batches have a cost too, particularly on a mechanical disk.
	if n == 0 {
		n = 16 << 10
	}
	// Permit a limited burst before sleeping. Small project files can share it
	// instead of paying a timer wake-up on every read.
	floor := now.Add(-time.Duration(int64(quantum) * int64(time.Second) / rate))
	if b.next.Before(floor) {
		b.next = floor
	}
	b.next = b.next.Add(time.Duration(int64(n) * int64(time.Second) / rate))
	return b.next.Sub(now)
}

func Wait(ctx context.Context, n int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b, _ := ctx.Value(budgetKey{}).(*Budget)
	if b == nil {
		return nil
	}
	if err := Yield(ctx); err != nil {
		return err
	}
	wait := b.reserve(n, time.Now())
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

type pacedReader struct {
	ctx context.Context
	src io.Reader
}

func (p pacedReader) Read(buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	buf = buf[:min(len(buf), quantum)]
	if err := Yield(p.ctx); err != nil {
		return 0, err
	}
	n, err := p.src.Read(buf)
	if n > 0 {
		if waitErr := Wait(p.ctx, n); waitErr != nil {
			return 0, waitErr
		}
	}
	return n, err
}

// Reader paces each bounded read, so interactive work starting mid-file takes effect.
func Reader(ctx context.Context, r io.Reader) io.Reader {
	if ctx.Value(budgetKey{}) == nil {
		return r
	}
	return pacedReader{ctx, r}
}
