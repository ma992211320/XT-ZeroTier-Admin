package meshtimezone

import (
	"errors"
	"path/filepath"
	"testing"
)

type fakeSystem struct {
	state  State
	store  Store
	fail   bool
	writes int
}

func (f *fakeSystem) Current() (State, error) { return f.state, nil }
func (f *fakeSystem) Set(s State) error {
	if _, err := f.store.Load(); err != nil {
		panic("timezone modified before snapshot")
	}
	f.writes++
	f.state = s
	if f.fail {
		return errors.New("interrupted after change")
	}
	return nil
}
func setup(t *testing.T) (Manager, *fakeSystem) {
	t.Helper()
	store := FileStore{Path: filepath.Join(t.TempDir(), "zone.json")}
	f := &fakeSystem{state: State{ID: "China Standard Time", DSTDisabled: true}, store: store}
	return Manager{System: f, Store: store}, f
}

func TestDisplayLanguageJournalRestoresDefaultSelection(t *testing.T) {
	m, system := setup(t)
	system.state = State{ID: "default"}
	english, korean := State{ID: "en-US"}, State{ID: "ko-KR"}
	m.Allow = func(s State) bool { return s == english || s == korean }
	for _, state := range []State{english, korean} {
		if err := m.Ensure(state); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Restore(); err != nil || system.state.ID != "default" {
		t.Fatalf("language was not restored: %+v %v", system.state, err)
	}
}
func TestFollowSeoulSingaporeTokyoPreservesOriginalAcrossRestart(t *testing.T) {
	m, f := setup(t)
	original := f.state
	for _, country := range []string{"KR", "SG", "JP"} {
		target, _, _ := ForCountry(country)
		if err := m.Ensure(target); err != nil {
			t.Fatal(err)
		}
		m = Manager{System: f, Store: m.Store}
		if err := m.Ensure(target); err != nil {
			t.Fatal(err)
		}
	}
	if f.writes != 3 {
		t.Fatal("unchanged zone rewritten", f.writes)
	}
	if err := m.Restore(); err != nil || f.state != original {
		t.Fatal(f.state, err)
	}
}
func TestInterruptedChangeAndInterruptedRestoreAreRetryable(t *testing.T) {
	m, f := setup(t)
	original := f.state
	target, _, _ := ForCountry("KR")
	f.fail = true
	if err := m.Ensure(target); err == nil {
		t.Fatal("interruption hidden")
	}
	if err := m.Restore(); err == nil {
		t.Fatal("restore interruption hidden")
	}
	f.fail = false
	if err := m.Restore(); err != nil || f.state != original {
		t.Fatal(f.state, err)
	}
}
func TestLaterManualChangeIsPreservedAndAutomaticFollowingPauses(t *testing.T) {
	m, f := setup(t)
	target, _, _ := ForCountry("KR")
	if err := m.Ensure(target); err != nil {
		t.Fatal(err)
	}
	f.state = State{ID: "Pacific Standard Time"}
	manual := f.state
	target, _, _ = ForCountry("JP")
	if err := m.Ensure(target); err == nil {
		t.Fatal("manual override ignored")
	}
	if err := m.Restore(); err != nil || f.state != manual {
		t.Fatal(f.state, err)
	}
}

type brokenStore struct{ Store }

func (b brokenStore) Save(Journal) error { return errors.New("disk full") }
func TestJournalFailurePreventsMutationAndUnknownCountryIsRejected(t *testing.T) {
	m, f := setup(t)
	m.Store = brokenStore{m.Store}
	target, _, _ := ForCountry("SG")
	if err := m.Ensure(target); err == nil || f.writes != 0 {
		t.Fatal(err, f.writes)
	}
	if _, _, err := ForCountry("US"); err == nil {
		t.Fatal("ambiguous country guessed")
	}
}
