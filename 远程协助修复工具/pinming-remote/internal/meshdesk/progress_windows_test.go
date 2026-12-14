package meshdesk

import (
	"os"
	"testing"
	"time"

	"pinming-remote/internal/meshagent"
	"pinming-remote/internal/meshwake"
)

func TestLiveProgressDoesNotAcknowledgeSaveDuringBusyRound(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	p := &winPlatform{}
	p.WriteStatus(meshagent.Status{Active: true, Mode: "smart"})
	if err := meshwake.Signal(kickPath()); err != nil {
		t.Fatal(err)
	}
	round := meshwake.Snapshot(kickPath())
	if err := meshwake.Signal(kickPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(processedKickPath(), round, 0600); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	state := a.LiveState()
	if !state.Status.Active || state.Requested == "" || state.Requested == state.Processed {
		t.Fatal("old active status falsely acknowledged newer settings", state)
	}
	if err := os.WriteFile(processedKickPath(), meshwake.Snapshot(kickPath()), 0600); err != nil {
		t.Fatal(err)
	}
	state = a.LiveState()
	if state.Requested != state.Processed {
		t.Fatal("completed round not acknowledged", state)
	}
}

func TestGatewayProbeReturnsOnFirstReply(t *testing.T) {
	calls := 0
	run := func(_ time.Duration, command string, args ...string) (string, error) {
		calls++
		if command != "ping" || args[1] != "1" {
			t.Fatal(command, args)
		}
		return "Reply: bytes=32 time=319ms TTL=64", nil
	}
	if !pingWith(run, "192.168.43.191") || calls != 1 {
		t.Fatal("healthy probe waited for unnecessary packets", calls)
	}
}

func TestGatewayProbeRetainsLostPacketTolerance(t *testing.T) {
	for _, success := range []bool{true, false} {
		calls := 0
		run := func(_ time.Duration, command string, args ...string) (string, error) {
			calls++
			if calls == 1 {
				return "Request timed out.", nil
			}
			if args[1] != "2" {
				t.Fatal("must retain two remaining attempts", args)
			}
			if success {
				return "Reply: TTL=64", nil
			}
			return "Destination host unreachable.", nil
		}
		if got := pingWith(run, "192.168.43.191"); got != success || calls != 2 {
			t.Fatal(got, success, calls)
		}
	}
}
