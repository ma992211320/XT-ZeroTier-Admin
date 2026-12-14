package main

import (
	"net/netip"
	"pinming-remote/internal/boxrelay"
	"pinming-remote/internal/relayjournal"
	"slices"
	"testing"
	"time"
)

type events []relayjournal.Event

func (e *events) Append(row relayjournal.Event) error { *e = append(*e, row); return nil }
func TestTimelineRequiresBusinessHandshake(t *testing.T) {
	peer := netip.MustParseAddrPort("10.42.0.2:443")
	c := netip.MustParseAddr("10.42.0.3")
	d := netip.MustParseAddr("10.42.0.4")
	names := map[netip.Addr]string{peer.Addr(): "aaaaaaaaaa", c: "cccccccccc", d: "dddddddddd"}
	rows := events{}
	inc := map[netip.AddrPort]incident{}
	now := time.Now()
	step := func(s string, via, pending, attempt netip.Addr) (int, int) {
		now = now.Add(time.Second)
		out := []boxrelay.Action{}
		if attempt.IsValid() {
			out = append(out, boxrelay.Action{ProbeTarget: peer.Addr(), To: attempt})
		}
		return recordStates("0123456789abcdef", []boxrelay.Status{{Target: peer, State: s, Via: via, PendingVia: pending}}, out, names, inc, &rows, now)
	}
	var no netip.Addr
	step("direct", no, no, no)
	step("searching", no, c, c)
	step("searching", no, no, no)
	step("searching", no, d, d)
	if x, y := step("trial", d, no, no); x != 1 || y != 0 {
		t.Fatal(x, y)
	}
	step("trial", d, no, no)
	if x, y := step("confirmed", d, no, no); x != 0 || y != 1 {
		t.Fatal(x, y)
	}
	step("direct", no, no, no)
	var got []string
	for _, r := range rows {
		got = append(got, r.Kind)
		if r.Incident != rows[0].Incident {
			t.Fatal("fragmented incident")
		}
	}
	if !slices.Equal(got, []string{"direct_failed", "candidate_tried", "probe_failed", "candidate_tried", "relay_selected", "business_restored", "direct_restored"}) || len(inc) != 0 {
		t.Fatal(got)
	}
}
