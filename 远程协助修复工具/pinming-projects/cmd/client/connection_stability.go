package main

import "time"

const storageOfflineGrace = 6 * time.Second

type storageProbeStability struct {
	key      string
	last     ConnState
	missedAt time.Time
	offline  bool
}

func (a *App) stabilizeStorageProbe(state ConnState) (ConnState, bool) {
	key := a.cli.ServerKey()
	a.mu.Lock()
	defer a.mu.Unlock()
	probe := &a.storageProbe
	if key != probe.key {
		*probe = storageProbeStability{key: key}
	}
	probe.offline = false
	switch state.Status {
	case "ok", "pending":
		probe.last = state
		probe.missedAt = time.Time{}
	case "offline":
		// Keep the last state while a previously reachable path is retried.
		// Faster, overlapping refreshes must not shorten this grace period.
		if state.Configured && probe.last.Host == state.Host && probe.last.Port == state.Port &&
			(probe.last.Status == "ok" || probe.last.Status == "pending") {
			now := time.Now()
			if probe.missedAt.IsZero() {
				probe.missedAt = now
			}
			if now.Sub(probe.missedAt) < storageOfflineGrace {
				return probe.last, true
			}
		}
		probe.offline = state.Configured
		fallthrough
	default:
		probe.last = ConnState{}
		probe.missedAt = time.Time{}
	}
	return state, false
}
