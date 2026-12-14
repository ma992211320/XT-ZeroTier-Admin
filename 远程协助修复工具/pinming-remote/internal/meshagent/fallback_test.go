package meshagent

import (
	"errors"
	"pinming-remote/internal/meshrule"
	"testing"
	"time"
)

func TestDelegatedWarmupPreparesExitWithoutStartingCore(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true)
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	if err := a.WarmRoutes(false); err != nil {
		t.Fatal(err)
	}
	if p.core || p.global != nil {
		t.Fatal("warmup changed routes")
	}
	// The control plane can fail during handoff: activation uses the prepared,
	// identity-bound snapshot instead of issuing a second API request.
	api.err = errors.New("control network timeout")
	route, err := a.PrepareFallback()
	if err != nil {
		t.Fatal(err)
	}
	if err = a.ActivatePrepared(route); err != nil {
		t.Fatal(err)
	}
	if !p.core || !p.status.Active {
		t.Fatal("prepared route not activated")
	}
}
func TestMissingOrExpiredBackupNeverClaimsPreparedExit(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true)
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	api.err = errors.New("timeout")
	if _, err := a.PrepareFallback(); err == nil {
		t.Fatal("missing config accepted")
	}
	if p.core || p.global != nil {
		t.Fatal("route changed")
	}
	api.err = nil
	if err := a.WarmRoutes(true); err != nil {
		t.Fatal(err)
	}
	now = now.Add(FallbackCacheAge + time.Second)
	api.err = errors.New("timeout")
	if _, err := a.PrepareFallback(); err == nil {
		t.Fatal("stale authorization accepted")
	}
}
func TestPreparedAuthorizationInvalidatedByIdentityNetworkAndEmptyResponse(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true)
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	if err := a.WarmRoutes(true); err != nil {
		t.Fatal(err)
	}
	route, err := a.PrepareFallback()
	if err != nil {
		t.Fatal(err)
	}
	original := p.token
	p.token = "other-user"
	if err = a.ActivatePrepared(route); err == nil {
		t.Fatal("cross-account cached route used")
	}
	p.token = original
	p.nets = []string{"other-network"}
	if err = a.ActivatePrepared(route); err == nil {
		t.Fatal("disconnected network used")
	}
	p.nets = []string{nw}
	api.routes = nil
	if err = a.WarmRoutes(true); err != nil {
		t.Fatal(err)
	}
	if _, err = a.PrepareFallback(); err == nil {
		t.Fatal("explicit removal replaced by old cache")
	}
}

func TestEmptySelectionIsNotAdvertisedAsPreparedFallback(t *testing.T) {
	a, _, api := setup(meshrule.ModeSmart, true)
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	api.routes = nil
	if err := a.WarmRoutes(true); err != nil {
		t.Fatal(err)
	}
	if a.FallbackConfigured() {
		t.Fatal("empty selection advertised as prepared")
	}
	api.routes = []Route{{NetworkID: nw, ExitID: 5, Gateway: "192.168.42.243"}}
	if err := a.WarmRoutes(true); err != nil || !a.FallbackConfigured() {
		t.Fatal("selected configuration missing", err)
	}
}
