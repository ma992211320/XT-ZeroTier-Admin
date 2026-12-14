package meshagent

import (
	"pinming-remote/internal/meshrule"
	"strings"
	"testing"
)

func TestApplicationProtectionOverridesServerModeAndDoesNotFailOpen(t *testing.T) {
	a, p, api := setup(meshrule.ModeApps, true, false, false, false, true)
	p.rules.Applications = []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}
	api.routes[0].Mode = meshrule.ModeGlobal
	if rules := a.rulesFor(api.routes[0]); rules.Mode != meshrule.ModeApps || len(rules.Applications) != 1 {
		t.Fatal("server mode dropped local protection", rules)
	}
	a.Once()
	if !p.core || p.global != nil {
		t.Fatal("application mode was not applied")
	}
	a.Once()
	a.Once()
	a.Once()
	if p.core || p.global != nil || !strings.Contains(p.status.Error, "保持阻断") || strings.Contains(p.status.Error, "恢复直连") {
		t.Fatal("fail-open", p.status)
	}
	a.Once()
	if !p.core || !p.status.Active {
		t.Fatal("exit recovery did not restart application routing", p.status)
	}
}

func TestFirstOfflineApplicationStartDoesNotReportDirectFallback(t *testing.T) {
	a, p, _ := setup(meshrule.ModeApps, false)
	p.rules.Applications = []meshrule.ApplicationPolicy{{ID: "codex", Paths: []string{`C:\Tools\codex.exe`}}}
	a.Once()
	if p.coreRun != 0 || !strings.Contains(p.status.Error, "保持阻断") {
		t.Fatal(p.status)
	}
}

func TestServerModeKeepsLocalDNSAndTimeZoneChoices(t *testing.T) {
	a, p, api := setup(meshrule.ModeSmart, true)
	p.rules.DNSProtection = true
	p.rules.FollowExitTimeZone = true
	api.routes[0].Mode = meshrule.ModeList
	api.routes[0].Items = []string{"example.org"}
	rules := a.rulesFor(api.routes[0])
	if rules.Mode != meshrule.ModeList || !rules.DNSProtection || !rules.FollowExitTimeZone {
		t.Fatal(rules)
	}
}
