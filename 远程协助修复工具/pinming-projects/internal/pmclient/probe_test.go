package pmclient

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestConnectionProbeRecordsLANFallbackAndReuse(t *testing.T) {
	lab := newRouteLab(t, nil)
	lab.cli.setLAN("127.0.0.2", "test")
	if err := lab.lan.Close(); err != nil {
		t.Fatal(err)
	}
	// Dropping the LAN route also closes idle connections. The first fallback
	// request can finish before the transport resumes pooling.
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		ctx, probe := lab.cli.TraceConnectionProbe(ctx)
		_, err := lab.cli.HelloCtx(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		report := probe.Report()
		var lanFailed, connected, reused bool
		for _, event := range report.Events {
			if event.Stage == "dial_done" && event.Route == "lan" && event.Cause != "" {
				lanFailed = true
			}
			if event.Stage == "connection" && event.Route == "zt" && strings.HasPrefix(event.Address, "127.0.0.1:") {
				connected = true
				reused = event.Reused
			}
		}
		if report.HTTPStatus != http.StatusOK || report.Failure != nil || !connected || lanFailed != (i == 0) || (i == 2 && !reused) {
			t.Fatalf("request %d: unexpected trace %+v", i+1, report)
		}
	}
}

func TestConnectionProbeDistinguishesResponseTimeoutAndSafeHTTPError(t *testing.T) {
	const secret = "test-device-secret"
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/hello" {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "SQLITE_BUSY " + secret})
	}))
	defer storage.Close()
	host, portText, _ := net.SplitHostPort(storage.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	client := New(&Config{Host: host, Port: port, Secret: secret})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	ctx, probe := client.TraceConnectionProbe(ctx)
	_, err := client.HelloCtx(ctx)
	report := probe.Report()
	if err == nil || report.Failure == nil || report.Failure.Stage != "wait_for_response" || report.Failure.Cause != "context deadline exceeded" || report.ElapsedMS < 190 {
		t.Fatalf("unexpected timeout trace: %+v, failure %+v, err %v", report, report.Failure, err)
	}
	ctx, probe = client.TraceConnectionProbe(context.Background())
	_, err = client.RegisterCtx(ctx)
	report = probe.Report()
	if err == nil || report.HTTPStatus != http.StatusBadRequest || report.Failure == nil || report.Failure.Stage != "storage_response" || report.Failure.Cause != "SQLITE_BUSY" {
		t.Fatalf("unexpected HTTP trace: %+v, failure %+v, err %v", report, report.Failure, err)
	}
	data, err := json.Marshal(report)
	if err != nil || strings.Contains(string(data), secret) {
		t.Fatal("credential escaped into diagnostics")
	}
}
