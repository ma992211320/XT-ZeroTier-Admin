// Package relayjournal records bounded, non-payload relay diagnostics.
package relayjournal

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"time"
)

const retention = 7 * 24 * time.Hour

type Event struct {
	NetworkID string `json:"-"`
	ID        string `json:"id"`
	Incident  string `json:"incident"`
	At        int64  `json:"at"`
	Kind      string `json:"kind"`
	Peer      string `json:"peer"`
	Relay     string `json:"relay,omitempty"`
	Reason    string `json:"reason,omitempty"`
	LatencyMS *int   `json:"latency_ms,omitempty"`
}

var networkID = regexp.MustCompile(`^[0-9a-f]{16}$`)
var nodeID = regexp.MustCompile(`^[0-9a-f]{10}$`)
var eventID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var validKinds = map[string]bool{"direct_failed": true, "relay_selected": true, "relay_failed": true, "direct_restored": true, "capacity_limited": true, "route_unavailable": true, "candidate_tried": true, "probe_failed": true, "business_restored": true}
var validReasons = map[string]bool{"": true, "timeout": true, "unreachable": true, "offline": true, "busy": true, "rate_limit": true, "auth": true, "expired": true, "route_conflict": true, "io": true, "ok": true}

func (e *Event) prepare(now time.Time) error {
	if e.At == 0 {
		e.At = now.Unix()
	}
	if e.ID == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		e.ID = hex.EncodeToString(b[:])
	}
	if !networkID.MatchString(e.NetworkID) || !eventID.MatchString(e.ID) || !eventID.MatchString(e.Incident) || !nodeID.MatchString(e.Peer) || (e.Relay != "" && !nodeID.MatchString(e.Relay)) || !validKinds[e.Kind] || !validReasons[e.Reason] || (e.LatencyMS != nil && (*e.LatencyMS < 0 || *e.LatencyMS > 60000)) || e.At <= now.Add(-retention).Unix() || e.At > now.Add(time.Minute).Unix() {
		return errors.New("无效的中转事件")
	}
	return nil
}
