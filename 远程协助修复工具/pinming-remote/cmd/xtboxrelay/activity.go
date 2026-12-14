package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/netip"
	"time"

	"pinming-remote/internal/boxrelay"
	"pinming-remote/internal/relayjournal"
)

type incident struct {
	id, state, via, pending string
	since                   time.Time
	unavailable             bool
}
type eventSink interface {
	Append(relayjournal.Event) error
}

func newIncident() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func recordStates(network string, status []boxrelay.Status, sent []boxrelay.Action, names map[netip.Addr]string, incidents map[netip.AddrPort]incident, j eventSink, now time.Time) (trials, verified int) {
	seen := make(map[netip.AddrPort]bool, len(status))
	for _, s := range status {
		peer := names[s.Target.Addr()]
		if peer == "" {
			continue
		}
		seen[s.Target] = true
		i, was := incidents[s.Target]
		if s.State == "direct" && !was {
			continue
		}
		if !was {
			i = incident{id: newIncident(), since: now}
		}
		via := names[s.Via]
		emit := func(kind, reason, candidate string) {
			_ = j.Append(relayjournal.Event{NetworkID: network, Incident: i.id, Kind: kind, Peer: peer, Relay: candidate, Reason: reason, At: now.Unix()})
		}
		if !was {
			emit("direct_failed", "unreachable", "")
		}
		if i.pending != "" && i.pending != names[s.PendingVia] {
			if i.pending != via && s.State != "direct" {
				emit("probe_failed", "timeout", i.pending)
			}
			i.pending = ""
		}
		for _, a := range sent {
			if a.ProbeTarget == s.Target.Addr() && names[a.To] != "" {
				emit("candidate_tried", "", names[a.To])
				i.pending = names[a.To]
			}
		}
		if s.State != i.state || i.via != via {
			if i.via != "" && (s.State == "searching" || (via != "" && via != i.via)) {
				emit("relay_failed", "unreachable", i.via)
			}
			switch s.State {
			case "direct":
				emit("direct_restored", "ok", "")
				delete(incidents, s.Target)
				continue
			case "trial", "confirmed":
				if via != i.via {
					emit("relay_selected", "ok", via)
				}
				if s.State == "confirmed" {
					emit("business_restored", "ok", via)
				}
			}
		}
		if s.State == "searching" && !i.unavailable && now.Sub(i.since) > time.Minute {
			emit("route_unavailable", "unreachable", "")
			i.unavailable = true
		}
		switch s.State {
		case "trial":
			trials++
		case "confirmed":
			verified++
		}
		i.state, i.via = s.State, via
		incidents[s.Target] = i
	}
	for p := range incidents {
		if !seen[p] {
			delete(incidents, p)
		}
	}
	return
}
