package meshclash

import (
	"errors"
	"reflect"
	"testing"
)

func TestNoAlternativeDoesNotPauseClash(t *testing.T) {
	var calls []string
	err := RunTakeover(TakeoverTransaction{Prepare: func() error { calls = append(calls, "prepare"); return errors.New("config timeout") }, Pause: func() error { calls = append(calls, "pause"); return nil }, Rollback: func() error { calls = append(calls, "rollback"); return nil }})
	if err == nil || !reflect.DeepEqual(calls, []string{"prepare"}) {
		t.Fatal(calls, err)
	}
}
func TestActivationDNSOrHTTPSFailureRestoresClashWithoutCommit(t *testing.T) {
	for _, failed := range []string{"pause", "activate", "verify", "commit"} {
		var calls []string
		step := func(name string) func() error {
			return func() error {
				calls = append(calls, name)
				if name == failed {
					return errors.New("injected failure")
				}
				return nil
			}
		}
		err := RunTakeover(TakeoverTransaction{Prepare: step("prepare"), Pause: step("pause"), Activate: step("activate"), Verify: step("verify"), Commit: step("commit"), Rollback: step("rollback")})
		if err == nil || calls[len(calls)-1] != "rollback" {
			t.Fatal(failed, calls, err)
		}
		if failed != "commit" {
			for _, call := range calls {
				if call == "commit" {
					t.Fatal("advertised success before verification", calls)
				}
			}
		}
	}
}
func TestLegacyPausedHandoffRecoversEvenWhenConfigUnavailable(t *testing.T) {
	restored := false
	err := RunTakeover(TakeoverTransaction{AlreadyPaused: true, Prepare: func() error { return errors.New("server unavailable") }, Rollback: func() error { restored = true; return nil }})
	if err == nil || !restored {
		t.Fatal("legacy paused Clash left stranded", err)
	}
}
func TestSuccessCommitsAfterVerificationAndNeverRollsBack(t *testing.T) {
	var calls []string
	step := func(name string) func() error { return func() error { calls = append(calls, name); return nil } }
	if err := RunTakeover(TakeoverTransaction{Prepare: step("prepare"), Pause: step("pause"), Activate: step("activate"), Verify: step("verify"), Commit: step("commit"), Rollback: step("rollback")}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"prepare", "pause", "activate", "verify", "commit"}) {
		t.Fatal(calls)
	}
}
