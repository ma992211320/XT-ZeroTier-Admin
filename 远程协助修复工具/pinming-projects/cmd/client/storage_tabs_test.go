package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pinming-projects/internal/account"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
)

const (
	tabsTestSecret = "storage-tabs-test-secret"
	tabsShareID    = "shared-id"
	tabsFileID     = "shared-file-id"
)

type tabsTestStorage struct {
	server    pmclient.KnownServer
	download  atomic.Int32
	account   atomic.Int32
	cleared   atomic.Int32
	rangeSeen chan string
	data      string
}

func newTabsTestStorage(t *testing.T, id string, beforeProjects func(context.Context)) *tabsTestStorage {
	t.Helper()
	storage := &tabsTestStorage{
		rangeSeen: make(chan string, 4),
		data:      id + " contents",
	}
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(data any) {
			_ = json.NewEncoder(w).Encode(proto.Resp{Success: true, Data: data})
		}
		if r.URL.Path == "/api/hello" {
			if r.Header.Get("Authorization") != "" {
				t.Errorf("%s received credentials for public Hello", id)
			}
			write(proto.DiscoverReply{Magic: proto.DiscoverMagic, APIVersion: proto.APIVersion, InstallID: id, ServerName: id})
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+tabsTestSecret {
			t.Errorf("%s did not receive the shared device credential for %s", id, r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/register":
			write(proto.RegisterResp{Status: "approved"})
		case "/api/me":
			write(proto.Me{AccountID: int(storage.account.Load())})
		case "/api/identity":
			if r.Method != http.MethodDelete {
				t.Errorf("unexpected identity request: %s", r.Method)
				return
			}
			storage.account.Store(0)
			storage.cleared.Add(1)
			write(nil)
		case "/api/shares":
			write([]proto.Share{{ID: tabsShareID, Name: id}})
		case "/api/projects":
			if got := r.URL.Query().Get("shareId"); got != tabsShareID {
				t.Errorf("%s received an unexpected share ID %q", id, got)
			}
			if beforeProjects != nil {
				beforeProjects(r.Context())
			}
			write([]proto.Project{{ID: "project-id", ShareID: tabsShareID, Name: id}})
		case "/api/download":
			if got := r.URL.Query().Get("f"); got != tabsFileID {
				t.Errorf("%s received an unexpected file ID %q", id, got)
			}
			storage.download.Add(1)
			select {
			case storage.rangeSeen <- r.Header.Get("Range"):
			default:
			}
			http.ServeContent(w, r, "test.txt", time.Time{}, strings.NewReader(storage.data))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(httpServer.Close)
	host, portText, err := net.SplitHostPort(httpServer.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	storage.server = pmclient.KnownServer{Host: host, Port: port, InstallID: id}
	return storage
}

func TestStorageTabsApprovingDeviceDoesNotReusePreviousAccount(t *testing.T) {
	isolateTabsTestConfig(t)
	storage := newTabsTestStorage(t, "A", nil)
	storage.account.Store(123)
	app, _ := startTabsTestApp(t)
	opened, err := app.OpenStorageTabs([]StorageTabTarget{{KnownServer: storage.server}})
	if err != nil {
		t.Fatal(err)
	}
	id := tabsTestID(t, opened, "A")
	tabsTestReady(t, app, id)
	if storage.account.Load() != 0 || storage.cleared.Load() != 1 {
		t.Fatal("previous website account should be cleared before the guest tab is usable")
	}
}

func TestStorageTabSavesBackupAddressesWithoutOpeningAnotherTab(t *testing.T) {
	isolateTabsTestConfig(t)
	storage := newTabsTestStorage(t, "A", nil)
	app, stop := startTabsTestApp(t)
	view, err := app.OpenStorageTabs([]StorageTabTarget{{KnownServer: storage.server}})
	if err != nil {
		t.Fatal(err)
	}
	id := tabsTestID(t, view, "A")
	server := storage.server
	server.BackupHosts = []string{" 192.168.80.135 ", "192.168.80.135"}
	view, err = app.OpenStorageTabs([]StorageTabTarget{{KnownServer: server}})
	want := []string{"192.168.80.135"}
	if err != nil || len(view.Tabs) != 1 || view.Tabs[0].ID != id || !slices.Equal(view.Tabs[0].BackupHosts, want) {
		t.Fatalf("updating an existing tab's backup addresses: %+v, %v", view, err)
	}
	stop()
	restarted, _ := startTabsTestApp(t)
	view = restarted.ListStorageTabs()
	if len(view.Tabs) != 1 || view.Tabs[0].ID != id || !slices.Equal(view.Tabs[0].BackupHosts, want) {
		t.Fatalf("restoring backup addresses: %+v", view)
	}
}

func TestStorageDiscoveryKeepsSameInstallationRoutesTogether(t *testing.T) {
	entry := ServerEntry{InstallID: "A", Host: "192.168.70.138", Port: 7820}
	for _, reply := range []proto.DiscoverReply{
		{InstallID: "A", Host: entry.Host, APIPort: entry.Port},
		{InstallID: "A", Host: "192.168.80.135", APIPort: entry.Port},
		{InstallID: "A", Host: "192.168.80.135", APIPort: entry.Port},
		{InstallID: "B", Host: "192.168.3.119", APIPort: entry.Port},
		{InstallID: "A", Host: "192.168.3.138", APIPort: entry.Port + 1},
		{InstallID: "A", Host: "119.29.29.29", APIPort: entry.Port},
	} {
		noteDiscoveredStorage(&entry, reply)
	}
	if entry.Host != "192.168.70.138" || !slices.Equal(entry.DiscoveredHosts, []string{"192.168.80.135"}) {
		t.Fatalf("grouped storage routes: %+v", entry)
	}
}

func isolateTabsTestConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := pmclient.SaveConfig(&pmclient.Config{
		DeviceID: "tabs-test-device", Secret: tabsTestSecret, PlacesMigrated: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func startTabsTestApp(t *testing.T) (*App, func()) {
	t.Helper()
	cfg, err := pmclient.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	app.startStorageTabs(ctx)
	stop := sync.OnceFunc(func() {
		app.tabs.shutdown()
		cancel()
	})
	t.Cleanup(stop)
	return app, stop
}

func tabsTestID(t *testing.T, view StorageTabsView, installID string) string {
	t.Helper()
	for _, tab := range view.Tabs {
		if tab.InstallID == installID {
			return tab.ID
		}
	}
	t.Fatalf("storage %q missing from %+v", installID, view)
	return ""
}

func tabsTestReady(t *testing.T, app *App, tabID string) {
	t.Helper()
	result, err := app.CallStorageTab(tabID, "GetState", nil)
	if state, ok := result.(ConnState); err != nil || !ok || state.Status != "ok" {
		t.Fatalf("storage %s not ready: %+v, %v", tabID, result, err)
	}
}

func tabsTestAssertOrigin(t *testing.T, result any, err error, origin string) {
	t.Helper()
	list, ok := result.([]proto.Project)
	if err != nil || !ok || len(list) != 1 || list[0].Name != origin || list[0].ShareID != tabsShareID {
		t.Fatalf("expected projects from %s, got %+v, %v", origin, result, err)
	}
}

func TestStorageTabsDispatchToOriginAndRestoreProfile(t *testing.T) {
	isolateTabsTestConfig(t)
	started, release := make(chan struct{}), make(chan struct{})
	allowReply := sync.OnceFunc(func() { close(release) })
	first := newTabsTestStorage(t, "storage-a", func(ctx context.Context) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	second := newTabsTestStorage(t, "storage-b", nil)
	app, stop := startTabsTestApp(t)
	t.Cleanup(allowReply)
	view, err := app.OpenStorageTabs([]StorageTabTarget{{KnownServer: first.server}, {KnownServer: second.server}})
	if err != nil || len(view.Tabs) != 2 {
		t.Fatalf("opening two storage tabs: %+v, %v", view, err)
	}
	a, b := tabsTestID(t, view, first.server.InstallID), tabsTestID(t, view, second.server.InstallID)
	if a == b || view.Active != a {
		t.Fatalf("unexpected initial tab selection: %+v", view)
	}
	tabsTestReady(t, app, a)
	tabsTestReady(t, app, b)
	for tab, name := range map[string]string{a: first.server.InstallID, b: second.server.InstallID} {
		result, err := app.CallStorageTab(tab, "Shares", nil)
		list, ok := result.([]proto.Share)
		if err != nil || !ok || len(list) != 1 || list[0].ID != tabsShareID || list[0].Name != name {
			t.Fatalf("expected share from %s, got %+v, %v", name, result, err)
		}
	}
	args := []json.RawMessage{json.RawMessage(strconv.Quote(tabsShareID))}
	firstCall := make(chan struct {
		data any
		err  error
	}, 1)
	go func() {
		data, err := app.CallStorageTab(a, "Projects", args)
		firstCall <- struct {
			data any
			err  error
		}{data, err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first storage never received its project request")
	}
	if view, err := app.ActivateStorageTab(b); err != nil || view.Active != b {
		t.Fatalf("activating B: %+v, %v", view, err)
	}
	result, err := app.CallStorageTab(b, "Projects", args)
	tabsTestAssertOrigin(t, result, err, second.server.InstallID)
	allowReply()
	select {
	case got := <-firstCall:
		tabsTestAssertOrigin(t, got.data, got.err, first.server.InstallID)
	case <-time.After(3 * time.Second):
		t.Fatal("first storage request did not finish")
	}
	if view, err := app.DisconnectStorageTab(a); err != nil || len(view.Tabs) != 1 || view.Active != b {
		t.Fatalf("closing A should preserve B: %+v, %v", view, err)
	}
	if _, err := app.CallStorageTab(a, "Shares", nil); err == nil {
		t.Fatal("closed storage still accepted a request")
	}
	result, err = app.CallStorageTab(b, "Projects", args)
	tabsTestAssertOrigin(t, result, err, second.server.InstallID)

	stop()
	restarted, stopRestarted := startTabsTestApp(t)
	view = restarted.ListStorageTabs()
	if len(view.Tabs) != 1 || view.Active != b || view.Tabs[0].ID != b {
		t.Fatalf("restart reopened the explicitly closed tab: %+v", view)
	}
	tabsTestReady(t, restarted, b)
	result, err = restarted.CallStorageTab(b, "Projects", args)
	tabsTestAssertOrigin(t, result, err, second.server.InstallID)
	if _, err := restarted.DisconnectStorageTab(b); err != nil {
		t.Fatal(err)
	}
	stopRestarted()
	empty, _ := startTabsTestApp(t)
	if view := empty.ListStorageTabs(); len(view.Tabs) != 0 || view.Active != "" {
		t.Fatalf("restart should remember that the last tab was closed: %+v", view)
	}
}

func TestStorageTabsRestoreAndResumeDownloadOnOrigin(t *testing.T) {
	isolateTabsTestConfig(t)
	first := newTabsTestStorage(t, "storage-a", nil)
	second := newTabsTestStorage(t, "storage-b", nil)
	dir := t.TempDir()
	const taskID, fileName, offset = "durable-task", "report.txt", 4
	stage := pmclient.DownloadStagePath(dir, first.server.InstallID, "GET:/api/download?f="+tabsFileID)
	if err := os.MkdirAll(filepath.Dir(stage), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stage, []byte(first.data[:offset]), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pmclient.SavePendingChecked([]pmclient.PendingUpload{{
		ID: taskID, Kind: "download", Name: fileName, LocalPath: dir,
		FileID: tabsFileID, Server: first.server.InstallID, Paused: true,
	}}); err != nil {
		t.Fatal(err)
	}
	app, stop := startTabsTestApp(t)
	view, err := app.OpenStorageTabs([]StorageTabTarget{{KnownServer: first.server}, {KnownServer: second.server}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := tabsTestID(t, view, first.server.InstallID), tabsTestID(t, view, second.server.InstallID)
	tabsTestReady(t, app, a)
	tabsTestReady(t, app, b)
	if q := app.tabs.queueForTask(taskID); q == nil {
		t.Fatal("paused download was not restored to its open storage")
	}
	if _, err := app.DisconnectStorageTab(a); err != nil {
		t.Fatal(err)
	}
	stop()
	restarted, _ := startTabsTestApp(t)
	tabsTestReady(t, restarted, b)
	if q := restarted.tabs.queueForTask(taskID); q != nil {
		t.Fatal("another storage adopted the closed tab's download")
	}
	view, err = restarted.OpenStorageTabs([]StorageTabTarget{{KnownServer: first.server}})
	if err != nil {
		t.Fatal(err)
	}
	a = tabsTestID(t, view, first.server.InstallID)
	tabsTestReady(t, restarted, a)
	if _, err := restarted.ActivateStorageTab(b); err != nil {
		t.Fatal(err)
	}
	restarted.ResumeTransfer(taskID)
	select {
	case got := <-first.rangeSeen:
		if got != "bytes=4-" {
			t.Fatalf("expected the persisted download offset, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("download did not resume on its original storage")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		for _, task := range restarted.ListTransfers() {
			if task.ID != taskID {
				continue
			}
			switch task.State {
			case "failed":
				t.Fatalf("resumed download failed: %+v", task)
			case "done":
				data, err := os.ReadFile(filepath.Join(dir, fileName))
				if err != nil || string(data) != first.data || task.StorageTabID != a ||
					first.download.Load() != 1 || second.download.Load() != 0 {
					t.Fatalf("resumed download lost scope or contents: %+v, %q, %v", task, data, err)
				}
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("resumed download did not complete")
		case <-poll.C:
		}
	}
}

func TestStorageNetworkPlacesPersistIndependently(t *testing.T) {
	isolateTabsTestConfig(t)
	const accountID = 25
	global := &pmclient.Config{
		NetworkPlaces: map[string]bool{tabsShareID: true}, PlacesMigrated: true,
	}
	first := *global
	loadScopedPlaceSettings(&first, accountID, "A", "A")
	second := *global
	loadScopedPlaceSettings(&second, accountID, "B", "A")
	if !first.PlaceOn(tabsShareID) || second.PlaceOn(tabsShareID) {
		t.Fatal("legacy network places should only be inherited by their original storage")
	}
	saveScopedPlaceSettings(global, &first, accountID, "A", "A", true)
	second.SetPlaceOn(tabsShareID, true)
	saveScopedPlaceSettings(global, &second, accountID, "B", "B", false)
	second.SetPlaceOn(tabsShareID, false)
	saveScopedPlaceSettings(global, &second, accountID, "B", "B", false)
	if err := pmclient.SaveConfig(global); err != nil {
		t.Fatal(err)
	}
	reopened, err := pmclient.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	first, second = *reopened, *reopened
	loadScopedPlaceSettings(&first, accountID, "A", "A")
	loadScopedPlaceSettings(&second, accountID, "B", "A")
	if !first.PlaceOn(tabsShareID) || second.PlaceOn(tabsShareID) {
		t.Fatal("disabling a shared ID on one storage changed the other storage")
	}
	other := *reopened
	loadScopedPlaceSettings(&other, accountID+1, "A", "A")
	if other.PlaceOn(tabsShareID) {
		t.Fatal("another website account inherited a migrated preference")
	}
}

func TestMultipleStorageTabsKeepNetworkPlacesOpen(t *testing.T) {
	isolateTabsTestConfig(t)
	if err := account.Save(&account.File{Token: "test-token", User: panel.User{ID: 25}}); err != nil {
		t.Fatal(err)
	}
	servers := make([]*tabsTestStorage, 0, 4)
	for _, id := range []string{"A", "B", "C", "D"} {
		storage := newTabsTestStorage(t, id, nil)
		storage.account.Store(25)
		servers = append(servers, storage)
	}
	app, _ := startTabsTestApp(t)
	tabs := make([]*managedStorageTab, 0, len(servers))
	app.tabs.mu.Lock()
	for _, storage := range servers {
		tabs = append(tabs, app.tabs.attachLocked(storedStorageTab{ID: storage.server.InstallID, KnownServer: storage.server}))
	}
	app.tabs.mu.Unlock()

	ports := make(map[int]bool)
	scopes := make(map[string]bool)
	for _, tab := range tabs {
		// A mounted direct tab has passed the same account check as the UI.
		if err := tab.app.verifyTabAccount(); err != nil {
			t.Fatal(err)
		}
		state, err := tab.app.SetShareNetworkPlace(tabsShareID, true)
		if err != nil || !state.Live || state.Count != 1 {
			t.Fatalf("%s could not mount: %+v, %v", tab.record.ID, state, err)
		}
		port, scope := tab.app.placeSrv.Port(), tab.app.networkPlaceScope()
		if ports[port] || scopes[scope] {
			t.Fatal("storage needs its own WebDAV address")
		}
		ports[port], scopes[scope] = true, true
	}

	scopeA := tabs[0].app.networkPlaceScope()
	if err := probePlacePort(tabs[0].app.placeSrv.Port(), scopeA); err != nil {
		t.Fatal(err)
	}
	if err := probePlacePort(tabs[1].app.placeSrv.Port(), scopeA); err == nil {
		t.Fatal("another storage answered on the same network-place scope")
	}
	tabs[0].app.ParkPlaces()
	for _, tab := range tabs[1:] {
		if err := probePlacePort(tab.app.placeSrv.Port(), tab.app.networkPlaceScope()); err != nil {
			t.Fatalf("parking storage A affected %s: %v", tab.record.ID, err)
		}
	}
}
