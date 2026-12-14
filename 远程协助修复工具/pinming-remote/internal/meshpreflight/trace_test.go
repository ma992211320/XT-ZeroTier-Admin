package meshpreflight

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTraceRejectsFallbackChallengeAndPrivateAddress(t *testing.T) {
	for _, raw := range []string{"<html>challenge</html>", "ip=127.0.0.1\nloc=KR", "ip=192.168.1.1\nloc=KR", "ip=198.18.0.5\nloc=KR", "ip=203.0.113.11\nloc=-", "ip=203.0.113.11\nip=8.8.8.8\nloc=KR"} {
		if _, _, _, err := ParseTrace(raw); err == nil {
			t.Fatal("accepted invalid trace", raw)
		}
	}
	ip, loc, warp, err := ParseTrace("ip=203.0.113.11\nloc=KR\nwarp=off\n")
	if err != nil || ip != "203.0.113.11" || loc != "KR" || warp != "off" {
		t.Fatal(ip, loc, warp, err)
	}
}

func TestIncompleteTraceNeverClaimsConsistency(t *testing.T) {
	traces := []Trace{}
	for _, d := range Domains {
		traces = append(traces, Trace{Domain: d, State: "observed", IP: "203.0.113.11", Country: "KR"})
	}
	if Consistency(traces) != "same" {
		t.Fatal(traces)
	}
	traces[2].State = "unknown"
	if Consistency(traces) != "unknown" {
		t.Fatal("missing trace passed")
	}
	traces[2].State, traces[2].IP = "observed", "8.8.8.8"
	if Consistency(traces) != "different" {
		t.Fatal("different exits passed")
	}
	traces[2] = traces[0]
	if Consistency(traces) != "unknown" {
		t.Fatal("duplicate domain passed")
	}
}

func TestProbeDoesNotFollowRedirectOrLeakResponseBody(t *testing.T) {
	for _, status := range []int{200, 302, 403} {
		calls := 0
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Host != "claude.ai" || r.URL.Scheme != "https" {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://example.invalid/"}}, Body: io.NopCloser(strings.NewReader("ip=203.0.113.11\nloc=KR\nwarp=off")), Request: r}, nil
		})}
		result := Probe(context.Background(), client, "claude.ai")
		if calls != 1 || (status == 200 && result.State != "observed") || (status != 200 && (result.State != "unknown" || result.IP != "")) {
			t.Fatal(calls, result)
		}
	}
}

func TestCoverageFindsUnprotectedGrandchildAndUnreadablePath(t *testing.T) {
	processes := []Process{{PID: 3, Parent: 2, Path: `C:\Tools\helper.exe`}, {PID: 2, Parent: 1}, {PID: 1, Path: `C:\Tools\CLAUDE.exe`}, {PID: 9, Path: `C:\other.exe`}}
	result := Coverage(processes, []string{`C:\Tools\claude.exe`})
	if len(result) != 3 || result[0].Covered || result[1].Covered || !result[2].Covered {
		t.Fatal(result)
	}
}
