package meshcorecheck

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWaitReadyWaitsForTunnelAfterControllerResponds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	checks := 0
	err := WaitReady(ctx, func() bool { return true }, func() error { return nil }, func(context.Context) error {
		checks++
		if checks < 3 {
			return errors.New("管理接口可用，但 XTMesh 网卡尚未就绪")
		}
		return nil
	}, time.Millisecond)
	if err != nil || checks != 3 {
		t.Fatal(checks, err)
	}
}

func TestWaitReadyKeepsRealFatalInsteadOfHarmlessMonitorWarning(t *testing.T) {
	fatal := "time=now level=error msg=\"Start TUN listening error: configure tun interface: Access is denied\""
	tail := fatal + "\ntime=now level=warning msg=\"[TUN] default interface changed by monitor, => 以太网\""
	err := WaitReady(context.Background(), func() bool { return true }, func() error {
		if line := FatalStartup(tail); line != "" {
			return errors.New(line)
		}
		return nil
	}, func(context.Context) error { return nil }, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "Access is denied") {
		t.Fatal(err)
	}
}

func TestWaitReadyTimeoutNamesMissingStage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	err := WaitReady(ctx, func() bool { return true }, func() error { return nil }, func(context.Context) error { return errors.New("XTMesh 网卡尚未就绪") }, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "XTMesh 网卡") || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestWaitReadyDoesNotAcceptProcessExitDuringProbe(t *testing.T) {
	alive := true
	err := WaitReady(context.Background(), func() bool { return alive }, func() error { return nil }, func(context.Context) error { alive = false; return nil }, time.Millisecond)
	if err == nil {
		t.Fatal("exited process accepted")
	}
}

func TestSessionTailKeepsCurrentFailureAndExcludesPreviousLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.log")
	if err := os.WriteFile(path, []byte("XT_POLICY old\nlevel=error msg=\"Start TUN listening error: old\"\nXT_POLICY current\nlevel=warning msg=\"[TUN] default interface changed by monitor, => 以太网\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tail := SessionTail(path)
	if strings.Contains(tail, "error: old") || FatalStartup(tail) != "" {
		t.Fatal(tail)
	}
}

func TestSessionFailureSurvivesMoreThanFortyLaterWarnings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.log")
	fatal := "level=error msg=\"Start TUN listening error: Wintun unavailable\""
	text := "XT_POLICY current\n" + fatal + "\n" + strings.Repeat("level=warning msg=\"[TUN] default interface changed by monitor\"\n", 45)
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(SessionTail(path), "Wintun") {
		t.Fatal("fixture should exceed display tail")
	}
	if SessionFailure(path) != fatal {
		t.Fatal("real TUN failure lost behind later warnings", SessionFailure(path))
	}
}
