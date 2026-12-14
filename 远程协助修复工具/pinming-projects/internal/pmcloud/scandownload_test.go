package pmcloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScanListRequiresStableSnapshotAcrossPages(t *testing.T) {
	version := "b"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		p := ScanPage{Entries: []ScanItem{{Name: "x"}}, Snapshot: "a", Binding: "root", More: true}
		if in["offset"] == float64(1) {
			if in["snapshot"] != "a" {
				t.Fatal("snapshot not pinned")
			}
			p.More = false
			p.Snapshot = version
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": p})
	}))
	defer srv.Close()
	c := &Client{API: API{Base: srv.URL, HTTP: srv.Client()}}
	if _, err := c.ScanList(context.Background(), "share", "", "", ""); err == nil {
		t.Fatal("cross-generation directory accepted")
	}
	version = "a"
	p, err := c.ScanList(context.Background(), "share", "", "", "")
	if err != nil || len(p.Entries) != 2 {
		t.Fatalf("entries=%v err=%v", p.Entries, err)
	}
}
