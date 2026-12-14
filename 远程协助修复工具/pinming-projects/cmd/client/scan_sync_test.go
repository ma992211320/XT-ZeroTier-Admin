package main

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pinming-projects/internal/account"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
)

func TestScanSyncWithStoragePermissionsAndIndependentTargets(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APPDATA", appData)
	t.Setenv("XDG_CONFIG_HOME", appData)
	if err := account.Save(&account.File{Token: "test-token", User: panel.User{ID: 17}}); err != nil {
		t.Fatal(err)
	}
	storage, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := srv.New(srv.Config{Store: storage, Version: "test", AdminToken: "admin",
		IdentityKey: func() (string, string, error) { return "archive-storage", "", nil }})
	server := httptest.NewServer(srv.Routes())
	defer server.Close()
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp(&pmclient.Config{Host: host, Port: port, InstallID: "archive-storage", DeviceID: "sync-client", Secret: store.NewSecret()})
	a.markConnOK(true)
	if _, err := a.cli.Register(); err != nil {
		t.Fatal(err)
	}
	if err := storage.SetDeviceStatus("sync-client", "approved", ""); err != nil {
		t.Fatal(err)
	}
	archive, records, first, second := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	shA, err := storage.CreateScanShare("档案", archive)
	if err != nil {
		t.Fatal(err)
	}
	shB, err := storage.CreateScanShare("记录", records)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := storage.CreateShare("项目", []string{"资料"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	permissions := map[string]store.Perm{shA.ID: {Download: true}, shB.ID: {Download: true}, proj.ID: {Download: true}}
	if err := storage.SetPerms("sync-client", permissions); err != nil {
		t.Fatal(err)
	}
	if err := a.SetScanSyncTarget(proj.ID, first, false); err == nil {
		t.Fatal("project share accepted as a scan sync target")
	}
	if err := a.SetScanSyncTarget(shA.ID, first, false); err != nil {
		t.Fatal(err)
	}
	if err := a.SetScanSyncTarget(shB.ID, first, true); err == nil {
		t.Fatal("two shares accepted the same local directory")
	}
	if err := a.SetScanSyncTarget(shB.ID, second, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetScanFolderSync(shA.ID, "2026", true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetScanFolderSync(shB.ID, "", true); err != nil {
		t.Fatal(err)
	}
	const selectedFile = "单文件/单独同步.txt"
	if err := a.SetScanFileSync(shA.ID, selectedFile, true); err != nil {
		t.Fatal(err)
	}
	writeScanSyncTestFile(t, filepath.Join(archive, filepath.FromSlash(selectedFile)), "单独同步的文件")
	writeScanSyncTestFile(t, filepath.Join(archive, "单文件", "旁边的文件.txt"), "本轮未选择")
	files, err := a.ScanSyncFileStatus(shA.ID, []string{selectedFile})
	if err != nil || files[selectedFile] != "missing" {
		t.Fatalf("before sync: %+v, %v", files, err)
	}
	archived := filepath.Join(archive, "2026", "表格.txt")
	synced := filepath.Join(first, "2026", "表格.txt")
	kept := filepath.Join(second, "记录.txt")
	writeScanSyncTestFile(t, archived, "年份档案")
	writeScanSyncTestFile(t, filepath.Join(archive, "未选择.txt"), "此层未选择")
	writeScanSyncTestFile(t, filepath.Join(records, "记录.txt"), "本机保留")
	a.scanSyncOnce(context.Background())
	assertScanSyncTestFile(t, synced, "年份档案")
	assertScanSyncTestFile(t, kept, "本机保留")
	files, err = a.ScanSyncFileStatus(shA.ID, []string{selectedFile, "单文件/旁边的文件.txt"})
	if err != nil || files[selectedFile] != "local" || files["单文件/旁边的文件.txt"] != "missing" {
		t.Fatalf("after single-file sync: %+v, %v", files, err)
	}
	if _, err := os.Stat(filepath.Join(first, "未选择.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unselected file should be missing, got %v", err)
	}
	writeScanSyncTestFile(t, archived, "新版档案")
	changedAt := time.Now().Add(time.Minute)
	if err := os.Chtimes(archived, changedAt, changedAt); err != nil {
		t.Fatal(err)
	}
	a.scanSyncOnce(context.Background())
	assertScanSyncTestFile(t, synced, "新版档案")
	if err := os.Remove(synced); err != nil {
		t.Fatal(err)
	}
	a.scanSyncOnce(context.Background())
	assertScanSyncTestFile(t, archived, "新版档案")
	assertScanSyncTestFile(t, synced, "新版档案")

	writeScanSyncTestFile(t, filepath.Join(first, "2026", "本机解压.txt"), "只在本机")
	if err := os.Remove(archived); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(records, "记录.txt")); err != nil {
		t.Fatal(err)
	}
	delete(permissions, shA.ID)
	if err := storage.SetPerms("sync-client", permissions); err != nil {
		t.Fatal(err)
	}
	a.scanSyncOnce(context.Background())
	assertScanSyncTestFile(t, synced, "新版档案")
	assertScanSyncTestFile(t, kept, "本机保留")
	permissions[shA.ID] = store.Perm{Download: true}
	if err := storage.SetPerms("sync-client", permissions); err != nil {
		t.Fatal(err)
	}
	a.scanSyncOnce(context.Background())
	if _, err := os.Stat(synced); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("mirrored deletion should remove the synced file, got %v", err)
	}
	assertScanSyncTestFile(t, filepath.Join(first, "2026", "本机解压.txt"), "只在本机")
	if _, err := os.Stat(filepath.Join(archive, "2026", "本机解压.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("local file should never be uploaded, got %v", err)
	}
	assertScanSyncTestFile(t, kept, "本机保留")

	writeScanSyncTestFile(t, archived, "保留旧目录的档案")
	a.scanSyncOnce(context.Background())
	assertScanSyncTestFile(t, synced, "保留旧目录的档案")
	if _, err := storage.RebindScanShare(shA.ID, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	a.scanSyncOnce(context.Background())
	assertScanSyncTestFile(t, synced, "保留旧目录的档案")
	views, err := a.ScanSyncSettings()
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range views {
		if view.ShareID == shA.ID && !strings.Contains(view.Error, "更换") {
			t.Fatalf("expected source change message: %+v", view)
		}
	}

	a.markConnOK(false)
	if err := a.SetScanFileSync(shA.ID, selectedFile, false); err != nil {
		t.Fatal(err)
	}
	assertScanSyncTestFile(t, filepath.Join(first, filepath.FromSlash(selectedFile)), "单独同步的文件")
	if got, err := a.scanSyncLocalFile(shA.ID, selectedFile); err != nil || got != filepath.Join(first, filepath.FromSlash(selectedFile)) {
		t.Fatalf("stopped file location resolved to %q, %v", got, err)
	}
	if opened, err := a.OpenScanSyncFile(shB.ID, selectedFile); err != nil || opened {
		t.Fatalf("a file from another share must fall back to online view, got %v, %v", opened, err)
	}
	if err := a.OpenScanSyncFolder(shA.ID, "2026/未下载"); err == nil || !strings.Contains(err.Error(), "等待同步") {
		t.Fatalf("opening a local copy should work through saved settings while offline, got %v", err)
	}
	if err := a.SetScanFolderSync(shA.ID, "2026", false); err != nil {
		t.Fatal(err)
	}
	if err := a.OpenScanSyncFolder(shA.ID, "2026"); err == nil || !strings.Contains(err.Error(), "未开启") {
		t.Fatalf("opening a paused sync via a stale menu must be rejected, got %v", err)
	}
	a.scanSync = newScanSyncState(a.scanSync.dir)
	views, err = a.ScanSyncSettings()
	if err != nil || len(views) != 2 {
		t.Fatalf("settings after reload = %+v, %v", views, err)
	}
	for _, view := range views {
		if view.ShareID == shA.ID {
			if enabled, exists := view.Folders["2026"]; !exists || enabled {
				t.Fatalf("expected explicit offline stop in saved settings: %+v", view.Folders)
			}
			if enabled, exists := view.Files[selectedFile]; !exists || enabled {
				t.Fatalf("expected the stopped file in saved settings: %+v", view.Files)
			}
		}
	}
}

func writeScanSyncTestFile(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertScanSyncTestFile(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil || string(got) != want {
		t.Fatalf("read %s: got %q, %v; want %q", name, got, err, want)
	}
}
