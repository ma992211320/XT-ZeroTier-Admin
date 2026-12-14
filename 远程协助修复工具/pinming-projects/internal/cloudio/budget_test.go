package cloudio

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"
)

func TestBudgetForegroundAndRecovery(t *testing.T) {
	now := time.Now()
	var idle, busy Budget
	idle.reserve(quantum, now)
	idleDelay := idle.reserve(quantum, now)
	done := busy.BeginForeground()
	busy.reserve(quantum, now)
	busyDelay := busy.reserve(quantum, now)
	if busyDelay <= idleDelay*8 {
		t.Fatalf("foreground did not reduce background budget: %v vs %v", busyDelay, idleDelay)
	}
	done()
	later := now.Add(quietPeriod * 2)
	busy.reserve(quantum, later)
	if got := busy.reserve(quantum, later); got != idleDelay {
		t.Fatalf("idle budget did not recover: %v", got)
	}
}

func TestPacedReadersShareBudgetAndCancel(t *testing.T) {
	var b Budget
	defer b.BeginTransfer()()
	ctx := WithBudget(context.Background(), &b)
	size := 256 << 10
	src := bytes.Repeat([]byte{1}, size)
	start := time.Now()
	result := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			n, err := io.Copy(io.Discard, Reader(ctx, bytes.NewReader(src)))
			if n != int64(size) {
				t.Errorf("copied %d", n)
			}
			result <- err
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	if time.Since(start) < 150*time.Millisecond {
		t.Fatal("parallel reads bypassed shared budget")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Reader(canceled, bytes.NewReader(src)).Read(make([]byte, 512)); err != context.Canceled {
		t.Fatalf("cancel: %v", err)
	}
}

func TestDirectoryOpenSuspendsAllBackgroundReaders(t *testing.T) {
	var b Budget
	done := b.BeginForeground()
	ctx, cancel := context.WithCancel(WithBudget(context.Background(), &b))
	defer cancel()
	resumed := make(chan error, 1)
	go func() { resumed <- Wait(ctx, 0) }()
	select {
	case <-resumed:
		t.Fatal("background work ran during project open")
	case <-time.After(25 * time.Millisecond):
	}
	done()
	select {
	case err := <-resumed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("did not resume after open")
	}
	done = b.BeginForeground()
	defer done()
	cancel()
	if err := Yield(ctx); err != context.Canceled {
		t.Fatal(err)
	}
}

type notifyRead struct {
	started chan struct{}
}

func (r notifyRead) Read(_ []byte) (int, error) {
	close(r.started)
	return 0, io.EOF
}

func TestForegroundOpenPrecedesDiskRead(t *testing.T) {
	var b Budget
	done := b.BeginForeground()
	ctx := WithBudget(context.Background(), &b)
	read := notifyRead{started: make(chan struct{})}
	result := make(chan error, 1)
	go func() {
		_, err := Reader(ctx, read).Read(make([]byte, 1))
		result <- err
	}()
	select {
	case <-read.started:
		t.Fatal("file read started while an open project request was active")
	case <-time.After(30 * time.Millisecond):
	}
	done()
	select {
	case err := <-result:
		if err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("file read did not resume")
	}
}
