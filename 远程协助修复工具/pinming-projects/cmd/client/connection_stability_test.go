package main

import (
	"testing"
	"time"

	"pinming-projects/internal/pmclient"
)

func TestStorageProbeKeepsLastStateDuringReconnectWindow(t *testing.T) {
	for _, initial := range []string{"ok", "pending"} {
		t.Run(initial, func(t *testing.T) {
			a := &App{cli: pmclient.New(&pmclient.Config{Host: "storage", Port: 7820})}
			offline := ConnState{Configured: true, Host: "storage", Port: 7820, Status: "offline"}
			connected := offline
			connected.Status = initial

			if got, held := a.stabilizeStorageProbe(offline); held || got.Status != "offline" {
				t.Fatalf("never-connected endpoint: %+v, held %v", got, held)
			}
			a.stabilizeStorageProbe(connected)
			if got, held := a.stabilizeStorageProbe(offline); !held || got.Status != initial {
				t.Fatalf("first miss: %+v, held %v", got, held)
			}
			a.stabilizeStorageProbe(connected)
			if _, held := a.stabilizeStorageProbe(offline); !held {
				t.Fatal("successful poll should reset the missed-poll count")
			}
			if got, held := a.stabilizeStorageProbe(offline); !held || got.Status != initial {
				t.Fatalf("a rapid second probe should not shorten the reconnect window: %+v, held %v", got, held)
			}
			a.storageProbe.missedAt = time.Now().Add(-storageOfflineGrace)
			if got, held := a.stabilizeStorageProbe(offline); held || got.Status != "offline" {
				t.Fatalf("after reconnect window: %+v, held %v", got, held)
			}
			a.stabilizeStorageProbe(connected)
			revoked := connected
			revoked.Status = "revoked"
			if got, held := a.stabilizeStorageProbe(revoked); held || got.Status != "revoked" {
				t.Fatalf("revocation must appear immediately: %+v, held %v", got, held)
			}
		})
	}
}
