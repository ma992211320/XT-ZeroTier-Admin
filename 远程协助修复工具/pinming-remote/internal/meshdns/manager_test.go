package meshdns

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBrowserWebRTCMigrationAndRecovery(t *testing.T) {
	m, f := setup(t)
	// Upgrade from the DNS-only v2 journal without losing original DNS values.
	policies := BrowserPolicies()
	old := Journal{Version: 1, Adapters: append([]Adapter(nil), f.adapters...)}
	for _, p := range policies[:4] {
		old.Policies = append(old.Policies, SavedPolicy{Policy: p})
		f.policies[p.Key+p.Name] = p.Target
	}
	if err := m.Store.Save(old); err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	j, err := m.Store.Load()
	if err != nil || len(j.Policies) != 7 {
		t.Fatal(j, err)
	}
	for _, p := range policies {
		if f.policies[p.Key+p.Name] != p.Target {
			t.Fatal("policy not installed", p)
		}
	}
	if policies[5].Name != "WebRtcLocalhostIpHandling" {
		t.Fatal("incorrect Edge policy")
	}
	var parts []string
	if err = json.Unmarshal([]byte(policies[6].Target.Text), &parts); err != nil || len(parts) != 1 {
		t.Fatal(err, parts)
	}
	var preferences map[string]struct {
		Value  bool
		Status string
	}
	if err = json.Unmarshal([]byte(parts[0]), &preferences); err != nil || preferences["media.peerconnection.enabled"].Value || preferences["media.peerconnection.enabled"].Status != "locked" {
		t.Fatal(err, preferences)
	}
	if err = m.Restore(); err != nil {
		t.Fatal(err)
	}
	for _, p := range policies {
		if f.policies[p.Key+p.Name].Exists {
			t.Fatal("WebRTC/DNS policy retained", p)
		}
	}
}

func TestWebRTCOrganizationConflictPreventsAllChanges(t *testing.T) {
	for _, index := range []int{4, 5, 6} {
		m, f := setup(t)
		p := BrowserPolicies()[index]
		v := p.Target
		v.Text = "existing organization policy"
		f.policies[p.Key+p.Name] = v
		if err := m.Ensure(); err == nil || f.writes != 0 {
			t.Fatal("WebRTC conflict overwritten", index, err)
		}
	}
}

type fakeSystem struct {
	adapters        []Adapter
	policies        map[string]Value
	store           Store
	failSet         bool
	failPolicy      bool
	failFlush       bool
	writes, flushes int
}

func (f *fakeSystem) Adapters() ([]Adapter, error) { return append([]Adapter(nil), f.adapters...), nil }
func (f *fakeSystem) SetDNS(a Adapter, servers []string, dhcp bool) error {
	if _, e := f.store.Load(); e != nil {
		panic("DNS mutated before recovery snapshot")
	}
	f.writes++
	for i := range f.adapters {
		if f.adapters[i].ID == a.ID {
			f.adapters[i].Servers = append([]string(nil), servers...)
			f.adapters[i].DHCP = dhcp
		}
	}
	if f.failSet {
		return errors.New("DNS set interrupted")
	}
	return nil
}
func (f *fakeSystem) ReadPolicy(p Policy) (Value, error) { return f.policies[p.Key+p.Name], nil }
func (f *fakeSystem) WritePolicy(p Policy, v Value) error {
	if _, e := f.store.Load(); e != nil {
		panic("browser mutated before recovery snapshot")
	}
	f.writes++
	if f.failPolicy {
		return errors.New("registry denied")
	}
	f.policies[p.Key+p.Name] = v
	return nil
}
func (f *fakeSystem) Flush() error {
	f.flushes++
	if f.failFlush {
		return errors.New("flush failed")
	}
	return nil
}
func setup(t *testing.T) (Manager, *fakeSystem) {
	t.Helper()
	store := FileStore{Path: filepath.Join(t.TempDir(), "recovery.json")}
	f := &fakeSystem{store: store, policies: map[string]Value{}, adapters: []Adapter{{ID: "wifi", Index: 3, Name: "Wi-Fi", Servers: []string{"114.114.114.114", "122.228.2.75"}, Active: true}, {ID: "ethernet", Index: 4, Name: "Ethernet", Servers: []string{"192.168.1.1"}, DHCP: true, Active: true}}}
	return Manager{System: f, Store: store}, f
}

func TestTakeoverRouterAndStaticDNSPreservesOriginalAcrossRestart(t *testing.T) {
	m, f := setup(t)
	original := append([]Adapter(nil), f.adapters...)
	if e := m.Ensure(); e != nil {
		t.Fatal(e)
	}
	for _, a := range f.adapters {
		if !Local(a) {
			t.Fatal("router or static DNS bypass", a)
		}
	}
	writes := f.writes
	flushes := f.flushes
	m = Manager{System: f, Store: m.Store}
	if e := m.Ensure(); e != nil {
		t.Fatal(e)
	}
	if writes != f.writes || flushes != f.flushes {
		t.Fatal("unchanged configuration rewritten/flushed")
	}
	// Interface indexes can be reused; only GUID identity controls restoration.
	f.adapters[0].Index = 99
	if e := m.Restore(); e != nil {
		t.Fatal(e)
	}
	for i, a := range f.adapters {
		if !reflect.DeepEqual(a.Servers, original[i].Servers) || a.DHCP != original[i].DHCP {
			t.Fatal("original configuration lost", a)
		}
	}
	for _, p := range BrowserPolicies() {
		if f.policies[p.Key+p.Name].Exists {
			t.Fatal("browser setting not restored")
		}
	}
	if _, e := m.Store.Load(); !errors.Is(e, ErrNoJournal) {
		t.Fatal(e)
	}
}
func TestNewInterfaceAndUserChangesDuringProtection(t *testing.T) {
	m, f := setup(t)
	if e := m.Ensure(); e != nil {
		t.Fatal(e)
	}
	f.adapters = append(f.adapters, Adapter{ID: "usb", Index: 5, Name: "USB", Active: true, DHCP: true, Servers: []string{"10.0.0.1"}})
	if e := m.Ensure(); e != nil {
		t.Fatal(e)
	}
	if !Local(f.adapters[2]) {
		t.Fatal("new interface bypass")
	}
	f.adapters[0].Servers = []string{"9.9.9.9"}
	p := BrowserPolicies()[0]
	external := Value{Exists: true, Kind: 1, Text: "secure"}
	f.policies[p.Key+p.Name] = external
	if e := m.Restore(); e != nil {
		t.Fatal(e)
	}
	if f.adapters[0].Servers[0] != "9.9.9.9" || f.policies[p.Key+p.Name] != external {
		t.Fatal("external changes overwritten")
	}
}
func TestPolicyConflictDoesNotTouchDNSOrBrowser(t *testing.T) {
	m, f := setup(t)
	p := BrowserPolicies()[0]
	f.policies[p.Key+p.Name] = Value{Exists: true, Kind: 1, Text: "secure"}
	if e := m.Ensure(); e == nil {
		t.Fatal("conflicting managed DoH accepted")
	}
	if f.writes != 0 {
		t.Fatal("changed conflicting policy")
	}
}
func TestInterruptedSetupAndRestoreKeepRecoveryData(t *testing.T) {
	m, f := setup(t)
	f.failSet = true
	if e := m.Ensure(); e == nil {
		t.Fatal("ignored mutation failure")
	}
	j, e := m.Store.Load()
	if e != nil || j.Adapters[0].Servers[0] != "114.114.114.114" {
		t.Fatal("original snapshot lost", j, e)
	}
	if e = m.Restore(); e == nil {
		t.Fatal("ignored restore failure")
	}
	f.failSet = false
	if e = m.Restore(); e != nil {
		t.Fatal(e)
	}
	if f.adapters[0].Servers[0] != "114.114.114.114" {
		t.Fatal("retry did not restore original")
	}
}
func TestFlushFailureIsRetriedWithoutLosingSnapshot(t *testing.T) {
	m, f := setup(t)
	f.failFlush = true
	if e := m.Ensure(); e == nil {
		t.Fatal("flush failure hidden")
	}
	f.failFlush = false
	if e := m.Ensure(); e != nil {
		t.Fatal(e)
	}
	if f.flushes != 2 {
		t.Fatal("pending flush not retried")
	}
	if e := m.Restore(); e != nil {
		t.Fatal(e)
	}
}

type failStore struct{ Store }

func (f failStore) Save(Journal) error { return errors.New("disk full") }
func TestSnapshotFailurePreventsAllMutations(t *testing.T) {
	m, f := setup(t)
	m.Store = failStore{m.Store}
	if e := m.Ensure(); e == nil {
		t.Fatal("disk failure ignored")
	}
	if f.writes != 0 {
		t.Fatal("mutated without snapshot")
	}
}
func TestMissingAdapterRetainsRecoveryUntilReconnected(t *testing.T) {
	m, f := setup(t)
	m.Ensure()
	saved := f.adapters[0]
	f.adapters = f.adapters[1:]
	if e := m.Restore(); e == nil {
		t.Fatal("missing adapter forgotten")
	}
	f.adapters = append(f.adapters, saved)
	if e := m.Restore(); e != nil {
		t.Fatal(e)
	}
}

func TestTamperedJournalCannotWriteArbitraryMachinePolicies(t *testing.T) {
	m, f := setup(t)
	bad := Journal{Version: 1, Policies: []SavedPolicy{{Policy: Policy{Key: `SYSTEM\CurrentControlSet\Services\Bad`, Name: "Start", Target: Value{Exists: true, Kind: 4}}, Before: Value{Exists: true, Kind: 4, Number: 2}}}}
	if e := m.Store.Save(bad); e != nil {
		t.Fatal(e)
	}
	if e := m.Restore(); e == nil {
		t.Fatal("tampered policy accepted")
	}
	if f.writes != 0 {
		t.Fatal("arbitrary policy write")
	}
}

func TestMissingFirstTUNDoesNotBlockOtherDNSOrBrowserRecovery(t *testing.T) {
	m, f := setup(t)
	f.adapters = append([]Adapter{{ID: "clash", Name: "Mihomo", Active: true, DHCP: true}}, f.adapters...)
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	removed := f.adapters[0]
	f.adapters = f.adapters[1:]
	err := m.Restore()
	var pending *PendingRecoveryError
	if !errors.As(err, &pending) {
		t.Fatal(err)
	}
	for _, a := range f.adapters {
		if Local(a) {
			t.Fatal("available adapter still stranded", a)
		}
	}
	for _, p := range BrowserPolicies() {
		if f.policies[p.Key+p.Name].Exists {
			t.Fatal("browser policies stranded")
		}
	}
	j, err := m.Store.Load()
	if err != nil || len(j.Adapters) != 1 || j.Adapters[0].ID != "clash" || len(j.Policies) != 0 {
		t.Fatal(j, err)
	}
	// Re-enabling protection must work even with the missing adapter's snapshot.
	if err = m.Ensure(); err != nil {
		t.Fatal("re-enable deadlocked", err)
	}
	f.adapters = append(f.adapters, removed)
	if err = m.Restore(); err != nil {
		t.Fatal(err)
	}
}
func TestForeignTUNNotTakenOver(t *testing.T) {
	m, f := setup(t)
	f.adapters = append(f.adapters, Adapter{ID: "clash", Name: "Mihomo", Active: true, DHCP: true, SkipManage: true})
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	if Local(f.adapters[2]) {
		t.Fatal("foreign TUN DNS changed")
	}
	j, _ := m.Store.Load()
	for _, a := range j.Adapters {
		if a.ID == "clash" {
			t.Fatal("foreign TUN journaled")
		}
	}
}

func TestTUNResolverMigrationPreservesOriginalAndEveryOwnedTarget(t *testing.T) {
	m, f := setup(t)
	original := append([]Adapter(nil), f.adapters...)
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{"198.19.16.2", "198.19.32.2"} {
		m.Resolver = peer
		if err := m.Ensure(); err != nil {
			t.Fatal(err)
		}
		for _, a := range f.adapters {
			if len(a.Servers) != 1 || a.Servers[0] != peer {
				t.Fatal("DNS not moved to peer", a)
			}
		}
	}
	j, err := m.Store.Load()
	if err != nil || len(j.Resolvers) != 3 {
		t.Fatal(j, err)
	}
	f.adapters[0].Servers = []string{"9.9.9.9"}
	if err = m.Restore(); err != nil {
		t.Fatal(err)
	}
	if f.adapters[0].Servers[0] != "9.9.9.9" || !reflect.DeepEqual(f.adapters[1].Servers, original[1].Servers) {
		t.Fatal("manual change or original DNS overwritten")
	}
}
func TestNonXTResolverIsRejectedBeforeMutation(t *testing.T) {
	m, f := setup(t)
	m.Resolver = "8.8.8.8"
	if err := m.Ensure(); err == nil || f.writes != 0 {
		t.Fatal(err, f.writes)
	}
	m.Store.Save(Journal{Version: 1, Resolvers: []string{"8.8.8.8"}})
	if err := m.Restore(); err == nil || f.writes != 0 {
		t.Fatal("tampered managed target accepted", err)
	}
}
