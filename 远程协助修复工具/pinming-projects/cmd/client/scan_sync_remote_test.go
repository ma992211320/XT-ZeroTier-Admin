package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"
	"testing/iotest"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/scansync"
	"pinming-projects/internal/store"
)

const scanSyncTestShare = "share"

type scanSyncTestClient struct {
	scan        map[string][]proto.ScanEntry
	errs        map[string]error
	rebound     string
	legacy      bool
	calls       []string
	verifyErr   error
	verifyMoved bool
}

func (f *scanSyncTestClient) ScanSyncListCtx(_ context.Context, _, rel string) (proto.ScanSyncListing, error) {
	f.calls = append(f.calls, "strict:"+rel)
	if f.legacy {
		return proto.ScanSyncListing{}, pmclient.ErrScanSyncUnsupported
	}
	binding := "first"
	if rel == "" && len(f.calls) > 1 {
		if f.verifyErr != nil {
			return proto.ScanSyncListing{}, f.verifyErr
		}
		if f.verifyMoved {
			binding = "moved"
		}
	}
	if rel != "" && rel == f.rebound {
		binding = "changed"
	}
	return proto.ScanSyncListing{Binding: binding, Entries: f.scan[rel]}, f.errs[rel]
}

func (f *scanSyncTestClient) ScanListMetadataCtx(_ context.Context, _, rel string) ([]proto.ScanEntry, error) {
	f.calls = append(f.calls, "legacy:"+rel)
	return f.scan[rel], f.errs[rel]
}

func (*scanSyncTestClient) OpenDownload(context.Context, string) (io.ReadCloser, int64, error) {
	panic("listing should not open downloads")
}

func syncTestScanEntry(folder, name string, dir bool) proto.ScanEntry {
	if folder != "" {
		folder += "/"
	}
	return proto.ScanEntry{ID: store.EncodeScanID(scanSyncTestShare, folder+name), Name: name, IsDir: dir,
		ModTime: "2026-11-16 12:00:00"}
}

func TestScanSyncSnapshotTraversesSelectedFolders(t *testing.T) {
	f := &scanSyncTestClient{scan: map[string][]proto.ScanEntry{
		"":         {syncTestScanEntry("", "档案", true), syncTestScanEntry("", "另一个", true), syncTestScanEntry("", "Other.txt", false)},
		"档案":       {syncTestScanEntry("档案", "开", true), syncTestScanEntry("档案", "关", true), syncTestScanEntry("档案", "Skip.txt", false)},
		"档案/开":     {syncTestScanEntry("档案/开", "子目录", true), syncTestScanEntry("档案/开", "合同.txt", false)},
		"档案/开/子目录": {},
	}}
	cfg := scansync.Config{Rules: map[string]bool{"档案/开": true, "档案/已删除": true}}
	remote := scanSyncRemote{client: f, shareID: scanSyncTestShare}
	got, err := remote.Snapshot(context.Background(), cfg)
	if err != nil || !got.AllowDeletes || got.Binding != "first" || len(got.Files) != 1 || got.Files[0].Path != "档案/开/合同.txt" {
		t.Fatalf("snapshot=%+v err=%v", got, err)
	}
	if want := []string{"档案/开", "档案/开/子目录"}; !reflect.DeepEqual(got.Dirs, want) {
		t.Fatalf("directories=%v want=%v", got.Dirs, want)
	}
	if want := []string{"strict:", "strict:档案", "strict:档案/开", "strict:档案/开/子目录", "strict:"}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls=%v want=%v", f.calls, want)
	}
}

func TestScanSyncSnapshotTraversesOnlyAncestorsOfSelectedFiles(t *testing.T) {
	f := &scanSyncTestClient{scan: map[string][]proto.ScanEntry{
		"":        {syncTestScanEntry("", "档案", true), syncTestScanEntry("", "旁支", true), syncTestScanEntry("", "根.txt", false)},
		"档案":      {syncTestScanEntry("档案", "2026", true), syncTestScanEntry("档案", "空目录", true)},
		"档案/2026": {syncTestScanEntry("档案/2026", "Contract.txt", false), syncTestScanEntry("档案/2026", "不选.txt", false)},
	}}
	cfg := scansync.Config{
		Rules:     map[string]bool{"档案": false},
		FileRules: map[string]bool{"档案/2026/contract.txt": true, "档案/2026/已删除.txt": true, "旁支/暂停.txt": false},
	}
	remote := scanSyncRemote{client: f, shareID: scanSyncTestShare}
	got, err := remote.Snapshot(context.Background(), cfg)
	if err != nil || !got.AllowDeletes || len(got.Dirs) != 0 || len(got.Files) != 1 || got.Files[0].Path != "档案/2026/Contract.txt" {
		t.Fatalf("snapshot=%+v err=%v", got, err)
	}
	if want := []string{"strict:", "strict:档案", "strict:档案/2026", "strict:"}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls=%v want=%v", f.calls, want)
	}
}

func TestScanSyncSnapshotRejectsIncompleteAndMixedBindings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []proto.ScanEntry
		err     error
		rebound string
	}{
		{name: "permission", err: errors.New("权限已撤销")},
		{name: "missing after parent listing", err: errors.New("绑定目录不可用")},
		{name: "unsupported on child", err: pmclient.ErrScanSyncUnsupported},
		{name: "rebound", entries: []proto.ScanEntry{}, rebound: "a"},
		{name: "null"},
		{name: "case collision", entries: []proto.ScanEntry{syncTestScanEntry("a", "b", false), syncTestScanEntry("a", "B", true)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &scanSyncTestClient{
				scan: map[string][]proto.ScanEntry{
					"":  {syncTestScanEntry("", "a", true), syncTestScanEntry("", "valid.txt", false)},
					"a": tc.entries,
				},
				errs:    map[string]error{"a": tc.err},
				rebound: tc.rebound,
			}
			remote := scanSyncRemote{client: f, shareID: scanSyncTestShare}
			got, err := remote.Snapshot(context.Background(), scansync.Config{Rules: map[string]bool{"": true}})
			if err == nil || got.AllowDeletes || len(got.Files) != 0 || len(got.Dirs) != 0 {
				t.Fatalf("snapshot=%+v err=%v calls=%v", got, err, f.calls)
			}
		})
	}
}

func TestScanSyncSnapshotLegacyKeepsDeletionsDisabled(t *testing.T) {
	f := &scanSyncTestClient{legacy: true, scan: map[string][]proto.ScanEntry{
		"": {syncTestScanEntry("", "a", false)},
	}}
	remote := scanSyncRemote{client: f, shareID: scanSyncTestShare}
	got, err := remote.Snapshot(context.Background(), scansync.Config{Rules: map[string]bool{"": true}})
	if err != nil || got.AllowDeletes || got.Binding != "" || len(got.Files) != 1 {
		t.Fatalf("legacy snapshot=%+v err=%v", got, err)
	}
	if !reflect.DeepEqual(f.calls, []string{"strict:", "legacy:"}) {
		t.Fatalf("legacy calls=%v", f.calls)
	}
}

func TestScanSyncSnapshotRechecksRootAfterDescendants(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		moved bool
	}{
		{name: "revoked", err: errors.New("权限已撤销")},
		{name: "rebound", moved: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &scanSyncTestClient{
				scan: map[string][]proto.ScanEntry{
					"":  {syncTestScanEntry("", "a", true)},
					"a": {syncTestScanEntry("a", "file", false)},
				},
				verifyErr: tc.err, verifyMoved: tc.moved,
			}
			remote := scanSyncRemote{client: f, shareID: scanSyncTestShare}
			got, err := remote.Snapshot(context.Background(), scansync.Config{Rules: map[string]bool{"": true}})
			if expected := []string{"strict:", "strict:a", "strict:"}; !reflect.DeepEqual(expected, f.calls) {
				t.Fatalf("calls=%v want=%v", f.calls, expected)
			}
			if err == nil || got.AllowDeletes || len(got.Files) != 0 || len(got.Dirs) != 0 {
				t.Fatalf("snapshot=%+v err=%v", got, err)
			}
		})
	}
}

type scanSyncTestDownloadClient struct {
	scanSyncTestClient
	body io.ReadCloser
	err  error
}

func (f scanSyncTestDownloadClient) OpenDownload(context.Context, string) (io.ReadCloser, int64, error) {
	return f.body, 0, f.err
}

func TestScanSyncDownloadDistinguishesSourceUnavailableAndMissingFile(t *testing.T) {
	for _, tc := range []struct {
		status      int
		unavailable bool
	}{
		{status: 0, unavailable: true},
		{status: http.StatusForbidden, unavailable: true},
		{status: http.StatusServiceUnavailable, unavailable: true},
		{status: http.StatusBadRequest},
		{status: http.StatusNotFound},
	} {
		failure := &pmclient.DownloadError{Status: tc.status, Message: "download failed"}
		remote := scanSyncRemote{client: &scanSyncTestDownloadClient{err: failure}}
		_, _, err := remote.OpenDownload(context.Background(), "file")
		if !errors.Is(err, failure) || errors.Is(err, scansync.ErrSourceUnavailable) != tc.unavailable {
			t.Errorf("status %d got %v", tc.status, err)
		}
	}
	body := io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))
	remote := scanSyncRemote{client: &scanSyncTestDownloadClient{body: body}}
	reader, _, err := remote.OpenDownload(context.Background(), "file")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	_, err = reader.Read(make([]byte, 1))
	if !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, scansync.ErrSourceUnavailable) {
		t.Fatalf("reading interrupted download: %v", err)
	}
}
