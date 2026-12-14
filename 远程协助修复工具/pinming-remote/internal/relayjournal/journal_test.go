package relayjournal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture() Event {
	return Event{NetworkID: "0123456789abcdef", Peer: "abcdef0123", Kind: "direct_failed", Reason: "timeout", Incident: strings.Repeat("a", 32)}
}

func TestBoundedPrivateSnapshots(t *testing.T) {
	now := time.Now()
	j, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	j.SetSession(fixture().NetworkID, "test-only-session", now.Add(time.Minute), "0102030405")
	for n := 0; n < maxEntries+32; n++ {
		e := fixture()
		e.ID = fmt.Sprintf("%032x", n+1)
		if err = j.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	if err = j.checkpoint(now); err != nil {
		t.Fatal(err)
	}
	if len(j.rows) != maxEntries || j.pending != maxPending || j.dropped < 32 {
		t.Fatal("journal grew past bounds")
	}
	raw, err := os.ReadFile(filepath.Join(j.dir, "events.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw)*2 >= 16<<20 || strings.Contains(string(raw), "test-only-session") {
		t.Fatal("disk or credentials boundary")
	}
	restored, err := Open(j.dir)
	if err != nil {
		t.Fatal(err)
	}
	if restored.pending != maxPending || restored.rows[len(restored.rows)-1].Owner != "0102030405" {
		t.Fatal("lost queued events")
	}
	if err = restored.checkpoint(now.Add(retention + 2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(restored.rows) != 0 || restored.pending != 0 {
		t.Fatal("old events retained")
	}
	restored.SetSession(fixture().NetworkID, "", now, "")
	e := fixture()
	e.Reason = "free-form data"
	if restored.Append(e) == nil {
		t.Fatal("accepted uncontrolled text")
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func TestOnlyLastCompletedServerHandoffIsStoredLocally(t *testing.T) {
	j, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	read := func() (*ServerHandoff, []byte) {
		t.Helper()
		if err := j.checkpoint(time.Now()); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(j.dir, "status.json"))
		if err != nil {
			t.Fatal(err)
		}
		var s Summary
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		if s.Queued != 0 || s.Active != 0 || s.Verified != 0 {
			t.Fatal("handoff changed counters")
		}
		return s.ServerHandoff, raw
	}
	if h, raw := read(); h != nil || strings.Contains(string(raw), "serverHandoff") {
		t.Fatal("unexpected initial handoff")
	}
	for _, result := range []string{"wait_fresh_syn_timeout", "listener_synack_timeout", "listener_accept_timeout",
		"gateway_failed", "listener_open_failed", "packet_inject_failed", "capture_failed", "listener_accept_failed", "owner_changed", "listener_accepted"} {
		start := time.Now().Unix()
		j.RecordServerHandoff(7, result)
		h, _ := read()
		if h == nil || h.Result != result || h.InterfaceIndex != 7 || h.At < start || h.At > time.Now().Unix() {
			t.Fatalf("unexpected handoff for %s: %+v", result, h)
		}
	}
	j.RecordServerHandoff(9, "raw private error")
	j.RecordServerHandoff(-1, "gateway_failed")
	h, raw := read()
	if h == nil || h.Result != "listener_accepted" || strings.Contains(string(raw), "raw private error") ||
		strings.Contains(string(raw), "wait_fresh_syn_timeout") {
		t.Fatal("unexpected data in handoff")
	}
	var obj struct {
		Handoff map[string]any `json:"serverHandoff"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil || len(obj.Handoff) != 3 {
		t.Fatal("unexpected handoff fields", err)
	}
	if _, err := os.Stat(filepath.Join(j.dir, "events.json")); !os.IsNotExist(err) {
		t.Fatal("handoff entered event history", err)
	}
}

func TestMemberSetupIssuesAreLocalAndClearOnRecovery(t *testing.T) {
	j, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := "0123456789abcdef", "1111111111111111", "2222222222222222"
	j.SetMemberSetupFailure(a, 18, "driver_open", 5)
	j.SetMemberSetupFailure(b, 7, "udp_socket", 10048)
	j.SetMemberSetupFailure(c, 3, "unexpected private data", 5)
	readStatus := func() Summary {
		t.Helper()
		if err := j.checkpoint(time.Now()); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(j.dir, "status.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, sensitive := range []string{a, b, c, "unexpected private data"} {
			if strings.Contains(string(raw), sensitive) {
				t.Fatal("unrecognized text or identity in status")
			}
		}
		var s Summary
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := readStatus()
	if s.Engines["driver_unavailable"] != 3 || len(s.MemberSetupIssues) != 2 ||
		s.MemberSetupIssues[0] != (MemberSetupIssue{7, "udp_socket", 10048}) ||
		s.MemberSetupIssues[1] != (MemberSetupIssue{18, "driver_open", 5}) {
		t.Fatal("missing per-interface details or aggregate count", s)
	}
	j.SetEngineState(a, "ready", 2, 1)
	j.SetEngineState(b, "", 0, 0)
	s = readStatus()
	if len(s.MemberSetupIssues) != 0 || s.Engines["driver_unavailable"] != 1 || s.Trials != 2 || s.Verified != 1 {
		t.Fatal("obsolete detail or incorrect counts after recovery", s)
	}
}

func TestStatusDisclosesOnlyBoundedOperationalValues(t *testing.T) {
	j, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := fixture()
	j.SetEngineState(e.NetworkID, "driver_unavailable", 1, 3)
	j.SetLocalCheck("api_unavailable")
	j.SetFirewallState(false, true)
	if err = j.Append(e); err != nil {
		t.Fatal(err)
	}
	if err = j.checkpoint(time.Now()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(j.dir, "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s Summary
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if !s.LocalUnavailable || s.LocalIssue != "api_unavailable" || s.CheckedAt <= 0 || s.FirewallState != "unavailable" || s.Engines["driver_unavailable"] != 1 || s.Trials != 1 || s.Verified != 3 || s.LastKind != e.Kind || s.LastReason != e.Reason || s.LastAt == 0 {
		t.Fatal("missing runtime or event state")
	}
	if strings.Contains(string(raw), e.Peer) || strings.Contains(string(raw), e.NetworkID) || strings.Contains(string(raw), e.Incident) {
		t.Fatal("identity disclosed in summary")
	}
	j.SetFirewallState(false, false)
	if j.firewallState != "waiting_adapter" {
		t.Fatal("missing wait-for-adapter state")
	}
	j.SetFirewallState(true, false)
	if j.firewallState != "" {
		t.Fatal("retained temporary firewall failure")
	}
	j.SetEngineState(e.NetworkID, "", 0, 0)
	if len(j.engines) != 0 {
		t.Fatal("retained departed network")
	}
}

func (r rtFunc) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }

func TestReportAckIsScopedAndComplete(t *testing.T) {
	original := reportClient
	defer func() { reportClient = original }()
	ok := false
	reportClient = &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer sample" || r.URL.String() != eventsURL || strings.Contains(string(data), fixture().NetworkID) {
			t.Fatal("invalid scope")
		}
		var in struct {
			Events []Event `json:"events"`
		}
		if json.Unmarshal(data, &in) != nil || len(in.Events) != 1 {
			t.Fatal("missing body")
		}
		reply := `{"ok":true,"data":{"accepted":0,"duplicates":0}}`
		if ok {
			reply = `{"ok":true,"data":{"accepted":0,"duplicates":1}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply)), Header: make(http.Header)}, nil
	})}
	events := []Event{fixture()}
	if _, err := SendEvents(context.Background(), "sample", events); err == nil {
		t.Fatal("partial ack treated as success")
	}
	ok = true
	if _, err := SendEvents(context.Background(), "sample", events); err != nil {
		t.Fatal(err)
	}
}

func TestRejectedEventDoesNotBlockUnrelatedEvents(t *testing.T) {
	j, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	j.SetSession(fixture().NetworkID, "token", now.Add(24*time.Hour), "0102030405")
	bad := fmt.Sprintf("%032x", 1)
	for i := 1; i <= 3; i++ {
		e := fixture()
		e.ID = fmt.Sprintf("%032x", i)
		if err = j.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan time.Time)
	calls := make(chan int, 8)
	exit := make(chan struct{})
	go func() {
		defer close(exit)
		j.maintain(ctx, func(_ context.Context, _ string, events []Event) (time.Duration, error) {
			calls <- len(events)
			if events[0].ID == bad {
				return 0, httpFailure(422)
			}
			return 0, nil
		}, ticks)
	}()
	defer func() { cancel(); <-exit }()
	for i, want := range []int{3, 2, 1, 2} {
		ticks <- now.Add(time.Duration(i) * time.Minute)
		select {
		case got := <-calls:
			if got != want {
				t.Fatalf("batch %d = %d, want %d", i, got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("valid events were blocked")
		}
	}
	// Receiving the next tick happens only after the prior acknowledgement.
	ticks <- now.Add(4 * time.Minute)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.pending != 1 || j.rows[0].Event.ID != bad || !j.rows[0].Pending {
		t.Fatal("isolated event was acknowledged or blocked unrelated events")
	}
}
