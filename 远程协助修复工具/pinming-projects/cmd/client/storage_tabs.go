package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/winsys"
)

type StorageTabView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	InstallID   string   `json:"installId"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	Status      string   `json:"status"`
	Route       string   `json:"route"`
	BackupHosts []string `json:"backupHosts,omitempty"`
}

type StorageTabsView struct {
	Tabs     []StorageTabView `json:"tabs"`
	Active   string           `json:"active"`
	Revision uint64           `json:"revision"`
}

type StorageTabTarget struct {
	pmclient.KnownServer
	DiscoveredHosts []string `json:"discoveredHosts,omitempty"`
}

type storedStorageTab struct {
	ID string `json:"id"`
	pmclient.KnownServer
}

type storageTabProfile struct {
	Tabs   []storedStorageTab `json:"tabs"`
	Active string             `json:"active"`
}

type managedStorageTab struct {
	record   storedStorageTab
	view     StorageTabView
	app      *App
	stop     context.CancelFunc
	closing  bool
	restored bool
	probeMu  sync.Mutex
	state    ConnState
	checked  time.Time
	account  int
	lastSave string
}

type storageTabs struct {
	app   *App
	ctx   context.Context
	path  string
	slots chan struct{}

	lifecycle sync.Mutex // structural operations, including a profile change
	journal   sync.Mutex // always write the latest queue snapshots in order
	mu        sync.Mutex
	account   int
	profiles  map[int]storageTabProfile
	open      []*managedStorageTab
	active    string
	pending   []pmclient.PendingUpload // tasks with no active queue
	finished  []tabProgress
	legacyKey string
	loadErr   error
	revision  uint64
}

func (a *App) startStorageTabs(ctx context.Context) {
	m := &storageTabs{
		app: a, ctx: ctx, path: filepath.Join(filepath.Dir(pmclient.ConfigPath()), "storage-tabs.json"),
		slots: make(chan struct{}, pmclient.QueueWorkers), account: a.accountID(),
		profiles: make(map[int]storageTabProfile),
	}
	cfg := a.cli.Config()
	legacy := pmclient.KnownServer{Host: cfg.Host, Port: cfg.Port, InstallID: cfg.InstallID, LANAddrs: cfg.LANAddrs}
	for _, known := range cfg.Servers {
		if known.InstallID != "" && known.InstallID == cfg.InstallID {
			legacy.Name = known.Name
			break
		}
	}
	legacy, _ = normalizeStorageTarget(legacy)
	if legacy.Host != "" {
		m.legacyKey = storageTargetKey(legacy)
	}
	data, err := os.ReadFile(m.path)
	firstRun := errors.Is(err, os.ErrNotExist)
	if err == nil {
		err = json.Unmarshal(data, &m.profiles)
		if m.profiles == nil {
			m.profiles = make(map[int]storageTabProfile)
		}
	}
	if firstRun && legacy.Host != "" {
		record := storedStorageTab{ID: rand.Text(), KnownServer: legacy}
		m.profiles[m.account] = storageTabProfile{Tabs: []storedStorageTab{record}, Active: record.ID}
	} else if err != nil && !firstRun {
		m.loadErr = fmt.Errorf("无法读取储存端标签：%w", err)
	}
	m.pending, err = pmclient.LoadPending()
	if err != nil && m.loadErr == nil {
		m.loadErr = fmt.Errorf("无法读取传输记录：%w", err)
	}
	for index := range m.pending {
		item := &m.pending[index]
		if item.Server == "" && legacy.Host != "" {
			item.Server = storageTargetKey(legacy)
		}
		if firstRun && item.Account == 0 {
			item.Account = m.account
		}
	}
	a.tabs = m
	m.restoreProfile()
}

func normalizeStorageTarget(server pmclient.KnownServer) (pmclient.KnownServer, error) {
	name := strings.Trim(strings.TrimSpace(server.Host), "[]")
	if ip := net.ParseIP(name); ip != nil {
		if ip.IsUnspecified() || ip.IsMulticast() {
			return pmclient.KnownServer{}, fmt.Errorf("请填写有效的储存端 IP")
		}
		name = ip.String()
	} else if !storageHostname(name) {
		return pmclient.KnownServer{}, fmt.Errorf("请填写有效的储存端 IP")
	}
	if server.Port == 0 {
		server.Port = proto.DefaultAPIPort
	}
	if server.Port < 1 || server.Port > 65535 {
		return pmclient.KnownServer{}, fmt.Errorf("储存端端口须在 1 至 65535 之间")
	}
	server.Host = strings.ToLower(name)
	if server.BackupHosts != nil {
		if len(server.BackupHosts) > 2 {
			return pmclient.KnownServer{}, fmt.Errorf("最多填写两个备用 IP")
		}
		backups := make([]string, 0, len(server.BackupHosts))
		for _, raw := range server.BackupHosts {
			ip := net.ParseIP(strings.TrimSpace(raw))
			if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() {
				return pmclient.KnownServer{}, fmt.Errorf("请填写有效的备用 IPv4 地址")
			}
			host := ip.To4().String()
			if host != server.Host && !slices.Contains(backups, host) {
				backups = append(backups, host)
			}
		}
		server.BackupHosts = backups
	}
	server.Name = strings.TrimSpace(server.Name)
	server.InstallID = strings.TrimSpace(server.InstallID)
	return server, nil
}

func storageHostname(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func storageTargetKey(server pmclient.KnownServer) string {
	if server.InstallID != "" {
		return server.InstallID
	}
	return storageEndpoint(server)
}

func storageEndpoint(server pmclient.KnownServer) string {
	return net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
}

func (m *storageTabs) snapshotLocked() StorageTabsView {
	out := StorageTabsView{Tabs: make([]StorageTabView, 0, len(m.open)), Active: m.active, Revision: m.revision}
	for _, tab := range m.open {
		out.Tabs = append(out.Tabs, tab.view)
	}
	return out
}

func (m *storageTabs) snapshot() StorageTabsView {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (a *App) ListStorageTabs() StorageTabsView {
	if a.tabs == nil {
		return StorageTabsView{Tabs: []StorageTabView{}}
	}
	return a.tabs.snapshot()
}

func (m *storageTabs) saveLocked() error {
	if m.loadErr != nil {
		return m.loadErr
	}
	profile := storageTabProfile{Tabs: make([]storedStorageTab, 0, len(m.open)), Active: m.active}
	for _, tab := range m.open {
		if !tab.closing {
			profile.Tabs = append(profile.Tabs, tab.record)
		}
	}
	data, err := json.MarshalIndent(m.profilesWith(profile), "", "  ")
	if err != nil {
		return err
	}
	if err := writeStorageTabs(m.path, data); err != nil {
		return err
	}
	m.profiles[m.account] = profile
	m.revision++
	return nil
}

func (m *storageTabs) profilesWith(current storageTabProfile) map[int]storageTabProfile {
	profiles := make(map[int]storageTabProfile, len(m.profiles)+1)
	for key, profile := range m.profiles {
		profiles[key] = profile
	}
	profiles[m.account] = current
	return profiles
}

func writeStorageTabs(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "storage-tabs-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (m *storageTabs) restoreProfile() {
	m.mu.Lock()
	profile := m.profiles[m.account]
	for _, record := range profile.Tabs {
		server, err := normalizeStorageTarget(record.KnownServer)
		if err == nil && m.findServerLocked(server) == nil {
			record.KnownServer = server
			if record.ID == "" || m.findLocked(record.ID) != nil {
				record.ID = rand.Text()
			}
			m.attachLocked(record)
		}
	}
	m.active = profile.Active
	if m.findLocked(m.active) == nil {
		m.active = ""
		if len(m.open) > 0 {
			m.active = m.open[0].record.ID
		}
	}
	tabs := append([]*managedStorageTab(nil), m.open...)
	m.revision++
	m.mu.Unlock()
	for _, tab := range tabs {
		m.startTab(tab)
	}
}

func (m *storageTabs) findLocked(id string) *managedStorageTab {
	for _, tab := range m.open {
		if tab.record.ID == id {
			return tab
		}
	}
	return nil
}

func (m *storageTabs) findServerLocked(server pmclient.KnownServer) *managedStorageTab {
	for _, tab := range m.open {
		old := tab.record.KnownServer
		if server.InstallID != "" && old.InstallID != "" {
			if server.InstallID == old.InstallID {
				return tab
			}
		} else if storageEndpoint(old) == storageEndpoint(server) {
			return tab
		}
	}
	return nil
}

func (a *App) OpenStorageTabs(servers []StorageTabTarget) (StorageTabsView, error) {
	m := a.tabs
	if m == nil {
		return a.ListStorageTabs(), fmt.Errorf("储存端标签还未就绪")
	}
	if len(servers) == 0 || len(servers) > 24 {
		return m.snapshot(), fmt.Errorf("请选择 1 至 24 台储存端")
	}
	normalized := make([]pmclient.KnownServer, len(servers))
	for i, target := range servers {
		var err error
		server := target.KnownServer
		server.LANAddrs = nil // use only addresses learned from the selected storage or saved profile
		normalized[i], err = normalizeStorageTarget(server)
		if err != nil {
			return m.snapshot(), err
		}
	}
	account := a.accountID()
	var checks sync.WaitGroup
	for i := range normalized {
		checks.Go(func() {
			verifyStorageTabTarget(m.ctx, &normalized[i], servers[i].DiscoveredHosts)
		})
	}
	checks.Wait()
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	if m.ctx.Err() != nil || m.account != account || account != a.accountID() {
		m.mu.Unlock()
		return m.snapshot(), fmt.Errorf("账号已切换，请重新添加储存端")
	}
	before := m.active
	var added []*managedStorageTab
	backupChanges := make(map[*managedStorageTab][]string)
	for _, server := range normalized {
		tab := m.findServerLocked(server)
		if tab == nil {
			tab = m.attachLocked(storedStorageTab{ID: rand.Text(), KnownServer: server})
			added = append(added, tab)
		} else if server.BackupHosts != nil && storageEndpoint(tab.record.KnownServer) == storageEndpoint(server) {
			if _, changed := backupChanges[tab]; !changed {
				backupChanges[tab] = tab.record.BackupHosts
			}
			tab.record.BackupHosts = server.BackupHosts
		}
		if m.active == "" || len(normalized) == 1 {
			m.active = tab.record.ID
		}
	}
	if err := m.saveLocked(); err != nil {
		m.active = before
		m.open = m.open[:len(m.open)-len(added)]
		for tab, previous := range backupChanges {
			tab.record.BackupHosts = previous
		}
		m.mu.Unlock()
		for _, tab := range added {
			tab.stop()
			tab.app.cli.Close()
		}
		return m.snapshot(), err
	}
	for tab := range backupChanges {
		tab.view.BackupHosts = slices.Clone(tab.record.BackupHosts)
		tab.app.cli.SetBackupHosts(tab.record.BackupHosts)
	}
	result := m.snapshotLocked()
	m.mu.Unlock()
	for _, tab := range added {
		m.startTab(tab)
	}
	return result, nil
}

// Discovery supplies hints. Accept an automatically discovered backup only
// after the endpoint independently reports the selected installation over HTTP.
func verifyStorageTabTarget(parent context.Context, server *pmclient.KnownServer, discovered []string) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	manualHosts := append([]string{server.Host}, server.BackupHosts...)
	hosts := slices.Clone(manualHosts)
	if server.InstallID != "" {
		for _, host := range discovered {
			ip := net.ParseIP(host)
			if len(hosts) >= len(manualHosts)+2 {
				break
			}
			if winsys.IsPrivateIPv4(ip) && !slices.Contains(hosts, ip.String()) {
				hosts = append(hosts, ip.String())
			}
		}
	}
	var checks sync.WaitGroup
	replies := make([]proto.DiscoverReply, len(hosts))
	for i, host := range hosts {
		checks.Go(func() {
			hello, err := pmclient.ProbeStorage(ctx, host, server.Port)
			if err == nil && (server.InstallID == "" || server.InstallID == hello.InstallID) {
				replies[i] = hello
			}
		})
	}
	checks.Wait()
	for i, hello := range replies {
		if hello.Magic == "" {
			continue
		}
		if i >= len(manualHosts) {
			server.BackupHosts = appendStorageBackup(server.BackupHosts, server.Host, hosts[i])
		}
	}
	for _, hello := range replies {
		if hello.Magic != "" {
			server.InstallID, server.Name, server.LANAddrs = hello.InstallID, hello.ServerName, hello.LANAddrs
			break
		}
	}
}

func (a *App) ActivateStorageTab(id string) (StorageTabsView, error) {
	m := a.tabs
	if m == nil {
		return a.ListStorageTabs(), fmt.Errorf("储存端标签还未就绪")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	tab := m.findLocked(id)
	if tab == nil || tab.closing {
		return m.snapshotLocked(), fmt.Errorf("该储存端标签已关闭")
	}
	if m.active != id {
		before := m.active
		m.active = id
		if err := m.saveLocked(); err != nil {
			m.active = before
			return m.snapshotLocked(), err
		}
	}
	return m.snapshotLocked(), nil
}

func (a *App) DisconnectStorageTab(id string) (StorageTabsView, error) {
	m := a.tabs
	if m == nil {
		return a.ListStorageTabs(), fmt.Errorf("储存端标签还未就绪")
	}
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	if err := m.flushPending(); err != nil {
		return m.snapshot(), fmt.Errorf("无法保留传输记录：%w", err)
	}
	m.mu.Lock()
	tab := m.findLocked(id)
	if tab == nil || tab.closing {
		m.mu.Unlock()
		return m.snapshot(), nil
	}
	before := m.active
	for index, candidate := range m.open {
		if candidate != tab {
			continue
		}
		if m.active == id {
			switch {
			case index+1 < len(m.open):
				m.active = m.open[index+1].record.ID
			case index > 0:
				m.active = m.open[index-1].record.ID
			default:
				m.active = ""
			}
		}
		break
	}
	tab.closing = true
	// First persist the user's decision, including an intentionally empty list.
	err := m.saveLocked()
	if err != nil {
		tab.closing = false
		m.active = before
		m.mu.Unlock()
		return m.snapshot(), err
	}
	m.mu.Unlock()
	m.stopTab(tab)
	m.moveClosedTab(tab)
	return m.snapshot(), nil
}

func withoutStorageTab(tabs []*managedStorageTab, remove *managedStorageTab) []*managedStorageTab {
	remaining := make([]*managedStorageTab, 0, len(tabs)-1)
	for _, tab := range tabs {
		if tab != remove {
			remaining = append(remaining, tab)
		}
	}
	return remaining
}

func storagePlaceScope(account int, key string) string {
	if account <= 0 || key == "" {
		return ""
	}
	return strconv.Itoa(account) + "/" + key
}

func loadScopedPlaceSettings(cfg *pmclient.Config, account int, key, legacyKey string) {
	if places, exists := cfg.ScopedNetworkPlaces[storagePlaceScope(account, key)]; exists {
		cfg.NetworkPlaces, cfg.PlacesMigrated, cfg.AddNetworkPlaces = maps.Clone(places), true, nil
	} else if account <= 0 || key != legacyKey {
		cfg.NetworkPlaces, cfg.PlacesMigrated, cfg.AddNetworkPlaces = nil, true, nil
	}
}

func saveScopedPlaceSettings(global, session *pmclient.Config, account int, oldKey, key string, legacyOwner bool) {
	scope := storagePlaceScope(account, key)
	if scope == "" || !session.PlacesMigrated {
		return
	}
	if global.ScopedNetworkPlaces == nil {
		global.ScopedNetworkPlaces = make(map[string]map[string]bool)
	}
	global.ScopedNetworkPlaces[scope] = maps.Clone(session.NetworkPlaces)
	if oldScope := storagePlaceScope(account, oldKey); oldScope != scope {
		delete(global.ScopedNetworkPlaces, oldScope)
	}
	if legacyOwner {
		global.NetworkPlaces, global.PlacesMigrated, global.AddNetworkPlaces = nil, true, nil
	}
}

func (m *storageTabs) attachLocked(record storedStorageTab) *managedStorageTab {
	ctx, cancel := context.WithCancel(m.ctx)
	cfg := m.app.cli.ConfigSnapshot()
	key := storageTargetKey(record.KnownServer)
	loadScopedPlaceSettings(cfg, m.account, key, m.legacyKey)
	if m.legacyKey == "" {
		m.legacyKey = key
	}
	cfg.ScopedNetworkPlaces = nil
	if cfg.DriveServer != "" && cfg.DriveServer != key || cfg.DriveServer == "" && m.legacyKey != key {
		cfg.DriveFolder, cfg.DriveSync = "", false
	}
	tab := &managedStorageTab{record: record, stop: cancel, account: m.account, lastSave: cfg.LastSave}
	tab.view = StorageTabView{ID: record.ID, Name: record.Name, InstallID: record.InstallID, Host: record.Host, Port: record.Port, Status: "connecting", BackupHosts: slices.Clone(record.BackupHosts)}
	if tab.view.Name == "" {
		tab.view.Name = record.Host
	}
	cli := pmclient.NewSession(cfg, record.KnownServer, func(snapshot pmclient.Config) error {
		return m.saveSession(tab, snapshot)
	})
	tab.app = newStorageApp(cli, ctx, m.slots)
	tab.app.tabManager, tab.app.tabID, tab.app.tabAccount = m, record.ID, tab.account
	tab.app.ctx = m.app.ctx // native dialogs and runtime events belong to the window
	tab.app.scanSync.scanSyncProfiles = m.app.scanSync.scanSyncProfiles
	m.open = append(m.open, tab)
	return tab
}

func (m *storageTabs) startTab(tab *managedStorageTab) {
	app := tab.app
	app.q.Start()
	app.q.SetJournal(func([]pmclient.PendingUpload) { _ = m.flushPending() })
	app.startCloudWatch()
	app.startScanSync()
	app.drive.Start()
	go func() {
		ticker := time.NewTicker(8 * time.Second)
		defer ticker.Stop()
		for {
			m.refresh(tab)
			select {
			case <-ticker.C:
			case <-app.workerContext().Done():
				return
			}
		}
	}()
}

func (m *storageTabs) saveSession(tab *managedStorageTab, cfg pmclient.Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if tab.closing || m.findLocked(tab.record.ID) != tab {
		return context.Canceled
	}
	oldKey := storageTargetKey(tab.record.KnownServer)
	if tab.record.InstallID == "" && cfg.InstallID != "" {
		tab.record.InstallID = cfg.InstallID
		if m.legacyKey == oldKey {
			m.legacyKey = cfg.InstallID
		}
	}
	for _, known := range cfg.Servers {
		if known.InstallID != "" && known.InstallID == cfg.InstallID {
			tab.record.Name, tab.record.LANAddrs, tab.record.LastUsed = known.Name, known.LANAddrs, known.LastUsed
			break
		}
	}
	key := storageTargetKey(tab.record.KnownServer)
	isLegacyStorage := m.legacyKey == key
	saveDirChanged := tab.lastSave != cfg.LastSave
	err := m.app.cli.UpdateConfig(func(global *pmclient.Config) {
		if saveDirChanged {
			global.LastSave = cfg.LastSave
		}
		if cfg.InstallID != "" {
			known := tab.record.KnownServer
			found := false
			for i, previous := range global.Servers {
				if previous.InstallID == known.InstallID {
					global.Servers[i], found = known, true
					break
				}
			}
			if !found {
				global.Servers = append(global.Servers, known)
			}
		}
		if isLegacyStorage {
			global.Host, global.Port, global.InstallID = cfg.Host, cfg.Port, cfg.InstallID
			global.LANAddrs = cfg.LANAddrs
		}
		saveScopedPlaceSettings(global, &cfg, tab.account, oldKey, key, isLegacyStorage)
		if global.DriveServer == key || global.DriveServer == oldKey || (global.DriveServer == "" && (isLegacyStorage || cfg.DriveServer == key)) {
			global.DriveFolder, global.DriveSync, global.DriveServer = cfg.DriveFolder, cfg.DriveSync, cfg.DriveServer
		}
	})
	if err != nil {
		return err
	}
	tab.lastSave = cfg.LastSave
	return m.saveLocked()
}

func (m *storageTabs) refresh(tab *managedStorageTab) ConnState {
	tab.probeMu.Lock()
	defer tab.probeMu.Unlock()
	if !tab.checked.IsZero() && time.Since(tab.checked) < 2*time.Second {
		return tab.state
	}
	if tab.app.workerContext().Err() != nil || tab.account != m.app.accountID() {
		return ConnState{Status: "offline", Message: "该储存端标签已关闭"}
	}
	state := tab.app.GetState()
	tab.state, tab.checked = state, time.Now()
	m.mu.Lock()
	if tab.closing || m.findLocked(tab.record.ID) != tab || tab.account != m.app.accountID() {
		m.mu.Unlock()
		return state
	}
	previousStatus, previousRoute, previousID, previousName := tab.view.Status, tab.view.Route, tab.view.InstallID, tab.view.Name
	tab.view.Status, tab.view.Route, tab.view.InstallID = state.Status, state.Route, tab.record.InstallID
	if state.ServerName != "" {
		tab.view.Name = state.ServerName
	}
	changed := previousStatus != tab.view.Status || previousRoute != tab.view.Route || previousID != tab.view.InstallID || previousName != tab.view.Name
	if changed {
		m.revision++
	}
	m.mu.Unlock()
	if changed {
		m.app.emit("storage-tabs", m.snapshot())
	}
	if state.Status == "ok" {
		m.restoreTabTasks(tab)
	}
	return state
}

func (m *storageTabs) restoreTabTasks(tab *managedStorageTab) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	if tab.restored || tab.closing || tab.account != m.app.accountID() {
		m.mu.Unlock()
		return
	}
	tab.restored = true
	key, endpoint := storageTargetKey(tab.record.KnownServer), storageEndpoint(tab.record.KnownServer)
	var ready []pmclient.PendingUpload
	adopted := make(map[string]bool)
	for _, task := range m.pending {
		if task.Account == tab.account && (task.Server == key || task.Server == endpoint) {
			task.Server = key
			ready = append(ready, task)
			adopted[task.ID] = true
		}
	}
	// Until Restore installs the tasks, leave the durable entries in the orphan list.
	// Its callback (and any later worker callback) sees the matching task IDs only once.
	m.mu.Unlock()
	tab.app.q.Restore(ready)
	m.journal.Lock()
	m.mu.Lock()
	kept := m.pending[:0]
	for _, task := range m.pending {
		if task.Account != tab.account || !adopted[task.ID] {
			kept = append(kept, task)
		}
	}
	m.pending = kept
	m.mu.Unlock()
	_ = m.writePending()
	m.journal.Unlock()
}

func (m *storageTabs) flushPending() error {
	m.journal.Lock()
	defer m.journal.Unlock()
	return m.writePending()
}

func (m *storageTabs) writePending() error {
	m.mu.Lock()
	if m.loadErr != nil {
		m.mu.Unlock()
		return m.loadErr
	}
	tabs := append([]*managedStorageTab(nil), m.open...)
	detached := append([]pmclient.PendingUpload(nil), m.pending...)
	m.mu.Unlock()
	items := make([]pmclient.PendingUpload, 0, len(detached))
	seen := make(map[string]bool)
	for _, tab := range tabs {
		for _, task := range tab.app.q.Pending() {
			task.Account = tab.account
			items = append(items, task)
			seen[task.ID] = true
		}
	}
	for _, task := range detached {
		if !seen[task.ID] {
			items = append(items, task)
		}
	}
	return pmclient.SavePendingChecked(items)
}

func (m *storageTabs) stopTab(tab *managedStorageTab) {
	app := tab.app
	tab.stop()
	app.video.close()
	// Give the old server a short chance to release document locks. An offline
	// tab must not gate windows, other queues, or account actions on HTTP timeouts.
	grace := time.AfterFunc(time.Second, app.cli.Close)
	app.cancelScanSync()
	app.drive.Stop()
	app.UnlockDriveAll()
	grace.Stop()
	app.cli.Close()
	app.ParkPlaces()
	app.q.Stop()
}

func (m *storageTabs) moveClosedTab(tab *managedStorageTab) {
	m.journal.Lock()
	defer m.journal.Unlock()
	m.mu.Lock()
	m.open = withoutStorageTab(m.open, tab)
	m.revision++
	seen := make(map[string]bool)
	for _, task := range tab.app.q.Pending() {
		task.Account = tab.account
		seen[task.ID] = true
		m.pending = append(m.pending, task)
	}
	for _, progress := range tab.app.q.List() {
		if !seen[progress.ID] {
			progress.Server = storageTargetKey(tab.record.KnownServer)
			m.finished = append(m.finished, tabProgress{Progress: progress, ServerName: tab.view.Name, account: tab.account})
		}
	}
	m.mu.Unlock()
	if err := m.writePending(); err != nil {
		m.app.emit("toast", map[string]any{"msg": "保存暂停任务失败：" + err.Error(), "err": true})
	}
}

func (m *storageTabs) changeAccount(account int) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	if m.account == account {
		m.mu.Unlock()
		return
	}
	_ = m.saveLocked()
	migrateGuest := m.account == 0 && account > 0
	for id := range m.profiles {
		if id > 0 {
			migrateGuest = false
			break
		}
	}
	tabs := append([]*managedStorageTab(nil), m.open...)
	for _, tab := range tabs {
		tab.closing = true
	}
	m.mu.Unlock()
	for _, tab := range tabs {
		m.stopTab(tab)
		tab.app.forgetIdentity()
		tab.app.cli.SetIdentity(nil)
		m.moveClosedTab(tab)
	}
	m.mu.Lock()
	if migrateGuest {
		m.profiles[account] = m.profiles[0]
		delete(m.profiles, 0)
		for i := range m.pending {
			if m.pending[i].Account == 0 {
				m.pending[i].Account = account
			}
		}
	}
	m.active = ""
	m.account = account
	m.mu.Unlock()
	m.restoreProfile()
	if migrateGuest {
		m.mu.Lock()
		_ = m.saveLocked()
		m.mu.Unlock()
		_ = m.flushPending()
	}
	m.app.emit("storage-tabs", m.snapshot())
}

func (m *storageTabs) shutdown() {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	_ = m.saveLocked()
	tabs := append([]*managedStorageTab(nil), m.open...)
	for _, tab := range tabs {
		tab.closing = true
	}
	m.mu.Unlock()
	for _, tab := range tabs {
		m.stopTab(tab)
		m.moveClosedTab(tab)
	}
}

func (m *storageTabs) clearRemoteIdentities() {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	tabs := append([]*managedStorageTab(nil), m.open...)
	m.mu.Unlock()
	var group sync.WaitGroup
	for _, tab := range tabs {
		tab.stop() // stop queued actions before clearing the stored device identity
		group.Go(func() {
			ctx, cancel := context.WithTimeout(m.ctx, 1500*time.Millisecond)
			defer cancel()
			_ = tab.app.cli.ClearIdentityCtx(ctx)
		})
	}
	group.Wait()
}
