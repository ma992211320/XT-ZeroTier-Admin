package meshclash

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConnectionsReadsAuthenticatedMetadataAndNeverMutates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/connections" || r.Header.Get("Authorization") != "Bearer local-test-secret" {
			t.Error("unexpected traffic request", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"uploadTotal":123,"downloadTotal":456,"connections":[{"id":"flow-1","upload":12,"download":45,"start":"2026-11-12T00:00:00Z","metadata":{"processPath":"C:\\Browser\\chrome.exe","host":"example.test","destinationIP":"203.0.113.1","destinationPort":"443","network":"tcp"},"chains":["出口"],"rule":"Match"}]}`))
	}))
	defer server.Close()
	client := &Client{URL: server.URL, HTTP: server.Client(), Secret: "local-test-secret"}
	snapshot, err := client.Connections(context.Background())
	if err != nil || snapshot.DownloadTotal != 456 || len(snapshot.Connections) != 1 || snapshot.Connections[0].Metadata.ProcessPath != `C:\Browser\chrome.exe` {
		t.Fatal(snapshot, err)
	}
}

func TestConnectionsRejectsMissingOrInvalidCounters(t *testing.T) {
	for _, body := range []string{`{}`, `{"uploadTotal":0,"downloadTotal":-1,"connections":[]}`, `{"uploadTotal":0,"downloadTotal":1}`, `{"uploadTotal":0,"downloadTotal":1,"connections":{}}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		client := &Client{URL: server.URL, HTTP: server.Client(), Secret: "do-not-display"}
		_, err := client.Connections(context.Background())
		server.Close()
		if err == nil || strings.Contains(err.Error(), client.Secret) {
			t.Fatal("invalid snapshot accepted or secret exposed", body, err)
		}
	}
}
