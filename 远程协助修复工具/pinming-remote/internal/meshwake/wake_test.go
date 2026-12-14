package meshwake

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSaveDuringWorkIsNotLost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kick")
	beforeWork := Snapshot(path)
	if err := Signal(path); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { Wait(path, beforeWork, time.Minute, time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("pending save was lost after a busy round")
	}
}

func TestNewSaveWakesSleepingWatcher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kick")
	if err := Signal(path); err != nil {
		t.Fatal(err)
	}
	observed := Snapshot(path)
	done := make(chan struct{})
	go func() { Wait(path, observed, time.Minute, time.Millisecond); close(done) }()
	if err := Signal(path); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("new request did not wake watcher")
	}
}

func TestUnchangedRequestDoesNotSpin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kick")
	if err := Signal(path); err != nil {
		t.Fatal(err)
	}
	observed := Snapshot(path)
	start := time.Now()
	Wait(path, observed, 25*time.Millisecond, time.Millisecond)
	if time.Since(start) < 20*time.Millisecond {
		t.Fatal("old request caused immediate retry")
	}
}
