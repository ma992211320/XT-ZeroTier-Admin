package meshtransport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fakeBackend struct {
	s                     networkSnapshot
	added, deleted        []Route
	addError, deleteError error
	forcedBest            *Route
	preferOld             bool
}

func fakeSystem() *fakeBackend {
	return &fakeBackend{s: networkSnapshot{
		Routes:   []Route{{"0.0.0.0/0", "192.168.3.1", 18, 180, 0, 3}},
		Adapters: []adapter{{18, 180, "Ethernet", 25, true, true}},
	}}
}
func (f *fakeBackend) Snapshot() (networkSnapshot, error) { return f.s, nil }
func (f *fakeBackend) Add(r Route) error {
	if f.addError != nil {
		return f.addError
	}
	f.added = append(f.added, r)
	f.s.Routes = append(f.s.Routes, r)
	return nil
}
func (f *fakeBackend) DeleteExact(r Route) error {
	if f.deleteError != nil {
		return f.deleteError
	}
	if containsRoute(f.s.Routes, r) {
		f.deleted = append(f.deleted, r)
		f.s.Routes = removeRoute(f.s.Routes, r)
	}
	return nil
}
func (f *fakeBackend) Best(ip string) (Route, error) {
	if f.forcedBest != nil {
		return *f.forcedBest, nil
	}
	if f.preferOld {
		for _, r := range f.s.Routes {
			if r.Prefix == ip+"/32" {
				return r, nil
			}
		}
	}
	for i := len(f.s.Routes) - 1; i >= 0; i-- {
		if f.s.Routes[i].Prefix == ip+"/32" {
			return f.s.Routes[i], nil
		}
	}
	return Route{}, errors.New("no host route")
}
func testManager(t *testing.T, f *fakeBackend) *Manager {
	t.Helper()
	m, e := newManager(filepath.Join(t.TempDir(), "owned.json"), f)
	if e != nil {
		t.Fatal(e)
	}
	return m
}

func TestEndpointsBootstrapAndPublicOnly(t *testing.T) {
	peers := `200 peers
 [{"paths":[]},{"paths":[{"address":"8.8.8.8/9993"},{"address":"192.168.1.1/9993"},{"address":"100.64.1.2/9993"},{"address":"198.19.16.2/9993"},{"address":"2001:db8::1/9993"},{"address":"not-ip/9993"}]}]`
	moons := `[{"roots":[{"stableEndpoints":["1.1.1.1/29002","8.8.8.8/9993"]}]}]`
	if got := ParseEndpoints(peers, moons); !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Fatal(got)
	}
	if got := ParseEndpoints(`[{"paths":[]}]`, moons); !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Fatal("missing root bootstrap", got)
	}
	if got := ParseEndpoints("timeout", `{broken}`); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestSyncRetainsOnEmptyAndIsIdempotent(t *testing.T) {
	f := fakeSystem()
	m := testManager(t, f)
	for _, ips := range [][]string{{"8.8.8.8", "192.168.110.125"}, nil, {"8.8.8.8"}, {"1.1.1.1"}} {
		if e := m.Sync(ips); e != nil {
			t.Fatal(e)
		}
	}
	if len(f.added) != 2 || len(f.deleted) != 0 || len(m.Owned()) != 2 {
		t.Fatal(f.added, f.deleted, m.Owned())
	}
	if !reflect.DeepEqual(m.Addresses(), []string{"1.1.1.1", "8.8.8.8"}) {
		t.Fatal(m.Addresses())
	}
	if e := m.Clear(); e != nil {
		t.Fatal(e)
	}
	if len(f.deleted) != 2 || len(m.Owned()) != 0 || len(m.Addresses()) != 0 {
		t.Fatal("clear state")
	}
	if _, err := os.Stat(m.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("successful clear left ownership journal", err)
	}
	if e := m.Clear(); e != nil {
		t.Fatal("repeated clear", e)
	}
}

func TestForeignExactRouteNotAdoptedOrDeleted(t *testing.T) {
	f := fakeSystem()
	r := Route{"8.8.8.8/32", "192.168.3.1", 18, 180, 1, 3}
	f.s.Routes = append(f.s.Routes, r)
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e != nil {
		t.Fatal(e)
	}
	if len(m.Owned()) != 0 || len(f.added) != 0 {
		t.Fatal("adopted foreign route")
	}
	if e := m.Clear(); e != nil {
		t.Fatal(e)
	}
	if !containsRoute(f.s.Routes, r) || len(f.deleted) != 0 {
		t.Fatal("deleted foreign route")
	}
}

func TestForeignPhysicalHostPolicyPreserved(t *testing.T) {
	f := fakeSystem()
	r := Route{"8.8.8.8/32", "192.168.3.2", 18, 180, 17, 3}
	f.s.Routes = append(f.s.Routes, r)
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e == nil {
		t.Fatal("must not replace user policy")
	}
	if len(f.added) != 0 || len(f.deleted) != 0 || !containsRoute(f.s.Routes, r) {
		t.Fatal("foreign route changed")
	}
}

func TestForeignHostOnDifferentAdapterNotPreempted(t *testing.T) {
	f := fakeSystem()
	r := Route{"8.8.8.8/32", "192.168.9.1", 24, 240, 7, 3}
	f.s.Routes = append(f.s.Routes, r)
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e == nil {
		t.Fatal("must respect another interface's explicit host route")
	}
	if len(f.added) != 0 || len(f.deleted) != 0 {
		t.Fatal("foreign policy was preempted")
	}
}

func TestModifiedOwnedRouteNotRemoved(t *testing.T) {
	f := fakeSystem()
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e != nil {
		t.Fatal(e)
	}
	r := m.Owned()[0]
	f.s.Routes = removeRoute(f.s.Routes, r)
	r.Metric = 25
	f.s.Routes = append(f.s.Routes, r)
	if e := m.Clear(); e != nil {
		t.Fatal(e)
	}
	if len(f.deleted) != 0 || !containsRoute(f.s.Routes, r) {
		t.Fatal("modified route was deleted")
	}
}

func TestRecoveryAndFailedClearKeepJournal(t *testing.T) {
	f := fakeSystem()
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e != nil {
		t.Fatal(e)
	}
	recovered, e := newManager(m.path, f)
	if e != nil {
		t.Fatal(e)
	}
	f.deleteError = errors.New("denied")
	if e = recovered.Clear(); e == nil {
		t.Fatal("expected deletion error")
	}
	again, e := newManager(m.path, f)
	if e != nil || len(again.Owned()) != 1 {
		t.Fatal("lost failed cleanup", e)
	}
	f.deleteError = nil
	if e = again.Clear(); e != nil {
		t.Fatal(e)
	}
}

func TestAddFailureRetainsPreviousRoutes(t *testing.T) {
	f := fakeSystem()
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e != nil {
		t.Fatal(e)
	}
	f.addError = errors.New("denied")
	if e := m.Sync([]string{"1.1.1.1"}); e == nil {
		t.Fatal("expected add failure")
	}
	if len(m.Owned()) != 1 || len(f.deleted) != 0 {
		t.Fatal("old path lost")
	}
	f.addError = nil
	if e := m.Sync(nil); e != nil {
		t.Fatal(e)
	}
	if len(m.Owned()) != 2 {
		t.Fatal("retry omitted desired address")
	}
}

func TestCompetingTUNRouteRequestsExcludeRetainsOwnership(t *testing.T) {
	f := fakeSystem()
	tun := Route{"8.8.8.8/32", "198.19.16.2", 21, 210, 0, 3}
	f.forcedBest = &tun
	m := testManager(t, f)
	var needs *NeedsExcludeError
	if e := m.Sync([]string{"8.8.8.8"}); !errors.As(e, &needs) {
		t.Fatal("expected typed competing route error", e)
	}
	if !reflect.DeepEqual(needs.Addresses, []string{"8.8.8.8"}) || len(m.Owned()) != 1 || len(f.deleted) != 0 {
		t.Fatal("lost ownership or deleted TUN")
	}
	recovered, e := newManager(m.path, f)
	if e != nil || len(recovered.Owned()) != 1 {
		t.Fatal("ownership not persisted", e)
	}
	f.forcedBest = nil
	if e = m.Sync(nil); e != nil {
		t.Fatal(e)
	}
	if len(f.added) != 1 {
		t.Fatal("recreated an existing route")
	}
}

func TestPhysicalGatewaySelectionIgnoresDownAndVirtual(t *testing.T) {
	f := fakeSystem()
	f.s.Adapters = append(f.s.Adapters, adapter{4, 40, "WLAN", 0, false, true}, adapter{11, 110, "ZeroTier", 0, true, false})
	f.s.Routes = append(f.s.Routes, Route{"0.0.0.0/0", "192.168.110.1", 4, 40, 0, 3}, Route{"0.0.0.0/0", "192.168.42.99", 11, 110, 0, 3})
	r, e := physicalDefault(f.s)
	if e != nil || r.InterfaceIndex != 18 {
		t.Fatal(r, e)
	}
	f.s.Adapters[0].Up = false
	if _, e = physicalDefault(f.s); e == nil {
		t.Fatal("picked down/virtual interface")
	}
}

func TestWANChangeAddsNewBeforeDeletingOld(t *testing.T) {
	f := fakeSystem()
	f.preferOld = true
	m := testManager(t, f)
	if e := m.Sync([]string{"8.8.8.8"}); e != nil {
		t.Fatal(e)
	}
	f.s.Routes[0] = Route{"0.0.0.0/0", "192.168.4.1", 19, 190, 0, 3}
	f.s.Adapters = append(f.s.Adapters, adapter{19, 190, "Ethernet2", 1, true, true})
	if e := m.Sync(nil); e != nil {
		t.Fatal(e)
	}
	if len(f.added) != 2 || len(f.deleted) != 1 || m.Owned()[0].InterfaceIndex != 19 {
		t.Fatal(f.added, f.deleted, m.Owned())
	}
}

func TestInvalidJournalCannotOwnCameraOrDefaultRoutes(t *testing.T) {
	for _, prefix := range []string{"0.0.0.0/0", "192.168.110.125/32", "8.8.8.0/24"} {
		path := filepath.Join(t.TempDir(), "journal.json")
		data, _ := json.Marshal(journal{Version: 1, Owned: []Route{{prefix, "192.168.3.1", 18, 180, 1, 3}}})
		if e := os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := newManager(path, fakeSystem()); e == nil {
			t.Fatal("accepted unsafe ownership", prefix)
		}
	}
}
