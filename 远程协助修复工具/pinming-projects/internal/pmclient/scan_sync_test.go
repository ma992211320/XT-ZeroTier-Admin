package pmclient

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestScanSyncListRequiresCompleteProtocolResponse(t *testing.T) {
	const valid = `{"success":true,"data":{"binding":"existing","entries":[]}}`
	for _, tc := range []struct {
		name string
		code int
		typ  string
		body string
		gzip bool
		ok   bool
		old  bool
	}{
		{name: "empty tree", code: http.StatusOK, body: valid, ok: true},
		{name: "old storage", code: http.StatusNotFound, typ: "text/plain; charset=utf-8", body: "404 page not found\n", old: true},
		{name: "permission denied", code: http.StatusForbidden, body: `{"success":false,"message":"没有权限"}`},
		{name: "protocol error", code: http.StatusNotFound, typ: "application/json", body: `{"success":false,"message":"目录不存在"}`},
		{name: "missing entries", code: http.StatusOK, body: `{"success":true,"data":{"binding":"existing"}}`},
		{name: "truncated gzip trailer", code: http.StatusOK, body: valid, gzip: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/api/scan/sync-list" || req.URL.Query().Get("path") != "公司资料/合同" ||
					req.Header.Get("Authorization") != "Bearer secret" {
					t.Errorf("wrong request: %v", req.URL)
				}
				if tc.typ != "" {
					w.Header().Set("Content-Type", tc.typ)
				}
				if tc.gzip {
					var raw bytes.Buffer
					zip := gzip.NewWriter(&raw)
					_, _ = io.WriteString(zip, tc.body)
					_ = zip.Close()
					w.Header().Set("Content-Encoding", "gzip")
					w.WriteHeader(tc.code)
					_, _ = w.Write(raw.Bytes()[:raw.Len()-8])
					return
				}
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer endpoint.Close()
			host, portText, err := net.SplitHostPort(endpoint.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			port, err := strconv.Atoi(portText)
			if err != nil {
				t.Fatal(err)
			}
			client := New(&Config{Host: host, Port: port, Secret: "secret"})
			got, err := client.ScanSyncListCtx(context.Background(), "share", "公司资料/合同")
			if tc.ok {
				if err != nil || got.Binding != "existing" || got.Entries == nil || len(got.Entries) != 0 {
					t.Fatalf("listing=%+v err=%v", got, err)
				}
				return
			}
			if err == nil || errors.Is(err, ErrScanSyncUnsupported) != tc.old {
				t.Fatalf("listing=%+v err=%v want legacy=%t", got, err, tc.old)
			}
		})
	}
}
