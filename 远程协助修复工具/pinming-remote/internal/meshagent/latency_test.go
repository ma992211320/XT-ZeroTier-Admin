package meshagent

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type latencyTransport func(*http.Request) (*http.Response, error)

func (f latencyTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestLatencyReportAPI(t *testing.T) {
	client := &Client{Base: "https://example.test", UserAgent: "xtmesh/1.1.1 (linux)"}
	client.HTTP = &http.Client{Transport: latencyTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "POST" || req.URL.Path != "/api/desktop/mesh/latency" || req.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("wrong request: %v", req)
		}
		var body struct {
			Node    string          `json:"node"`
			Samples []LatencySample `json:"samples"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Node != "1111111111" || len(body.Samples) != 1 || body.Samples[0].LatencyMS != 123 || body.Samples[0].AgeMS != 100 {
			t.Fatalf("wrong JSON: %+v", body)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"data":{"watch_seconds":42}}`))}, nil
	})}
	seconds, err := client.ReportLatency("token", "1111111111", []LatencySample{{NetworkID: "aaaaaaaaaa000001", ExitID: 5, Gateway: "192.168.1.2", LatencyMS: 123, AgeMS: 100}})
	if err != nil || seconds != 42 {
		t.Fatalf("seconds=%d err=%v", seconds, err)
	}
}

func TestLatencyMeasuresEveryExitAndDeduplicatesGateway(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	var got []LatencySample
	r := NewLatencyReporter(func(ip string) int {
		mu.Lock()
		calls[ip]++
		mu.Unlock()
		if ip == "192.168.1.3" {
			return -1
		}
		return 123
	}, func(token, node string, samples []LatencySample) (int, error) {
		if token != "token" || node != "1111111111" {
			t.Error("wrong device credentials")
		}
		got = samples
		return 40, nil
	})
	networks := []Network{
		{NetworkID: "net1", Exits: []Exit{{ID: 5, Label: "首尔", Gateway: "192.168.1.2", Ready: true}, {ID: 6, Label: "香港", Gateway: "192.168.1.3", Ready: true}, {ID: 7, Gateway: "bad", Ready: true}, {ID: 8, Gateway: "192.168.1.4", Ready: false}}},
		{NetworkID: "net2", Exits: []Exit{{ID: 9, Gateway: "192.168.1.2", Ready: true}}},
		{NetworkID: "other", Exits: []Exit{{ID: 10, Gateway: "192.168.9.2", Ready: true}}},
	}
	r.Configure("token", "1111111111", []string{"net1", "net2"}, networks, 0)
	r.Once()
	if len(calls) != 0 {
		t.Fatal("probed while no admin was watching")
	}
	r.Configure("token", "1111111111", []string{"net1", "net2"}, networks, 45)
	r.Once()
	if len(got) != 3 || len(calls) != 2 || calls["192.168.1.2"] != 1 || calls["192.168.1.3"] != 1 {
		t.Fatalf("unexpected samples/probes: %+v %+v", got, calls)
	}
	if got[0].LatencyMS != 123 || got[1].LatencyMS != -1 || got[2].LatencyMS != 123 {
		t.Fatalf("wrong RTTs: %+v", got)
	}
	for _, sample := range got {
		if sample.AgeMS < 0 || sample.AgeMS > 1000 {
			t.Fatalf("invalid age: %+v", sample)
		}
	}
	r.Configure("", "", nil, nil, 45)
	r.Once()
	if calls["192.168.1.2"] != 1 {
		t.Fatal("probed after logout")
	}
}

func TestLatencyStopsAfterWatchExpiresAndLimitsConcurrency(t *testing.T) {
	var mu sync.Mutex
	active, peak := 0, 0
	reports := 0
	r := NewLatencyReporter(func(ip string) int {
		mu.Lock()
		active++
		if active > peak {
			peak = active
		}
		mu.Unlock()
		time.Sleep(time.Millisecond)
		mu.Lock()
		active--
		mu.Unlock()
		return 0
	}, func(_, _ string, s []LatencySample) (int, error) { reports++; return 0, nil })
	n := Network{NetworkID: "net"}
	for i := 1; i <= 10; i++ {
		n.Exits = append(n.Exits, Exit{ID: i, Ready: true, Gateway: "192.168.1." + strconv.Itoa(i)})
	}
	r.Configure("token", "node", []string{"net"}, []Network{n}, 45)
	r.Once()
	r.Once()
	if peak > 4 || peak < 2 || reports != 1 {
		t.Fatalf("peak=%d reports=%d", peak, reports)
	}
}

func TestParsePingLatency(t *testing.T) {
	for _, tc := range []struct {
		out string
		ms  int
	}{
		{"64 bytes: time=123.4 ms\n64 bytes: time=124.6 ms", 124},
		{"64 bytes: time<1 ms", 1},
		{"64 bytes: time=0.123 ms", 0},
		{"100% packet loss", -1},
	} {
		if got := ParsePingLatency(tc.out); got != tc.ms {
			t.Errorf("%q: got %d want %d", tc.out, got, tc.ms)
		}
	}
}
