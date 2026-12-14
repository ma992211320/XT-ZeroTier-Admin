package main

import (
	"testing"
	"time"
)

func TestForceStopConfirmationCannotTargetRestartedProcess(t *testing.T) {
	now := time.Now()
	id := stopIdentity{pid: 100, created: 10}
	approval := stopApproval{until: now.Add(time.Minute), token: "account-a", targets: map[stopIdentity]bool{id: true}}
	if !forceStopAllowed(approval, "account-a", now, []stopIdentity{id}) {
		t.Fatal("confirmed original process should be permitted")
	}
	if forceStopAllowed(approval, "account-b", now, []stopIdentity{id}) {
		t.Fatal("account change must invalidate confirmation")
	}
	if forceStopAllowed(approval, "account-a", now.Add(time.Minute), []stopIdentity{id}) {
		t.Fatal("expired confirmation must be rejected")
	}
	if forceStopAllowed(approval, "account-a", now, []stopIdentity{{pid: 100, created: 20}}) {
		t.Fatal("reused PID must never target a restarted app")
	}
	if forceStopAllowed(approval, "account-a", now, []stopIdentity{{pid: 101, created: 10}}) {
		t.Fatal("another process must never be targeted")
	}
}
