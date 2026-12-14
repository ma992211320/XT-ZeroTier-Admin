package main

import "time"

type stopIdentity struct {
	pid     uint32
	created uint64
}
type stopApproval struct {
	until   time.Time
	token   string
	targets map[stopIdentity]bool
}

func forceStopAllowed(approval stopApproval, token string, now time.Time, current []stopIdentity) bool {
	if token != approval.token || !now.Before(approval.until) || len(current) == 0 {
		return false
	}
	for _, id := range current {
		if !approval.targets[id] {
			return false
		}
	}
	return true
}
