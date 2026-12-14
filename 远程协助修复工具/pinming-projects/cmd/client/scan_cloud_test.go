package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/scansync"
	"testing"
)

func TestScanCloudSourcesAndVerifiedTransfer(t *testing.T) {
	payload := []byte("测试扫描内容")
	sum := sha256.Sum256(payload)
	version := "00000000000000000000000000000001"
	status := 200
	item := pmcloud.ScanItem{Path: "项目/表.xls", Name: "表.xls", Size: int64(len(payload)), FileID: 229, MTime: 1612100000, SHA256: hex.EncodeToString(sum[:])}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer device-account" {
			t.Error("missing auth")
			http.Error(w, "", 401)
			return
		}
		if r.URL.Path == "/api/desktop/pmcloud/scan/download" {
			if r.Method != "GET" || r.URL.Query().Get("file_id") != "229" || r.URL.Query().Get("install_id") != "storage" {
				t.Error("wrong source")
			}
			if status != 200 {
				w.WriteHeader(status)
				return
			}
			if r.Header.Get("Range") == "bytes=1-3" {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 1-3/%d", len(payload)))
				w.WriteHeader(206)
				_, _ = w.Write(payload[1:4])
				return
			}
			_, _ = w.Write(payload)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["device_id"] != "member" || req["install_id"] != "storage" {
			t.Error("incorrect scope")
		}
		var data any
		if r.URL.Path == "/api/desktop/pmcloud/scan/shares" {
			data = map[string]any{"shares": []pmcloud.ScanShare{{ID: "scan", Name: "资料", Snapshot: version, Download: true}, {ID: "denied"}}}
		} else {
			var entries []pmcloud.ScanItem
			switch req["path"] {
			case "":
				entries = []pmcloud.ScanItem{{Name: "项目", Path: "项目", IsDir: true}}
			case "项目":
				entries = []pmcloud.ScanItem{item}
				if req["snapshot"] != version {
					t.Error("unpinned directory")
				}
			default:
				t.Error("unexpected directory")
			}
			data = pmcloud.ScanPage{Entries: entries, Binding: "fixed-root", Snapshot: version}
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	}))
	defer server.Close()
	c := &pmcloud.Client{API: pmcloud.API{Base: server.URL, Token: "device-account", HTTP: server.Client()}, InstallID: "storage", DeviceID: "member"}
	ctx := context.Background()
	sh, err := scanShares(ctx, c)
	if err != nil || len(sh) != 1 || sh[0].CanUpload || !sh[0].CanDownload {
		t.Fatalf("scan shares=%v %v", sh, err)
	}
	other := *c
	other.InstallID = "other"
	id := scanCloudID(c, item)
	if _, err = decodeScanCloud(&other, id); err == nil {
		t.Fatal("cross-storage id accepted")
	}
	response, err := openScanResponse(ctx, c, id, "bytes=1-3")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != 206 || !bytes.Equal(b, payload[1:4]) {
		t.Fatal("invalid range")
	}
	s := cloudScanSource{client: c, share: "scan"}
	dir := t.TempDir()
	config := scansync.Config{LocalDir: dir, Rules: map[string]bool{"": true}}
	manifest := filepath.Join(t.TempDir(), "manifest.sqlite")
	result, err := scansync.Run(ctx, s, config, manifest)
	if err != nil || result.Downloaded != 1 || result.AllowDeletes {
		t.Fatalf("sync %+v %v", result, err)
	}
	file := filepath.Join(dir, "项目", "表.xls")
	b, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(b, payload) {
		t.Fatal("wrong data")
	}
	list, err := scanZipList(ctx, c, pmclient.Task{ShareID: "scan", CloudSnapshot: version, FileIDs: []string{id}})
	if err != nil || len(list) != 1 {
		t.Fatalf("zip list %v, %v", list, err)
	}
	var buf bytes.Buffer
	if err = writeScanZip(ctx, c, &buf, list, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	zipRead, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(zipRead.File) != 1 || zipRead.File[0].Name != "项目/表.xls" {
		t.Fatal("missing zip file", err)
	}
	item.MTime += 10
	item.SHA256 = hex.EncodeToString(make([]byte, 32))
	_, err = scansync.Run(ctx, s, config, manifest)
	if err == nil {
		t.Fatal("hash change was accepted")
	}
	b, _ = os.ReadFile(file)
	if !bytes.Equal(b, payload) {
		t.Fatal("lost local file on checksum mismatch")
	}
	status = http.StatusForbidden
	_, err = openScanResponse(ctx, c, id, "")
	if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	status = http.StatusNotFound
	_, err = openScanResponse(ctx, c, id, "")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestScanCloudAccessDeniedDistinguishesTransientLookupErrors(t *testing.T) {
	for _, err := range []error{errCloudIdentityMissing, os.ErrPermission, &pmcloud.Error{HTTP: 403}, &pmcloud.Error{Code: "CLOUD_OFF"}} {
		if !scanCloudAccessDenied(err) {
			t.Errorf("missing denial for %v", err)
		}
	}
	for _, err := range []error{context.DeadlineExceeded, &pmcloud.Error{HTTP: 503}, errors.New("connection reset"), nil} {
		if scanCloudAccessDenied(err) {
			t.Errorf("treated transient as revoked: %v", err)
		}
	}
}
