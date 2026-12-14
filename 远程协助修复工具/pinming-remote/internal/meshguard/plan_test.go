package meshguard

import (
	"pinming-remote/internal/meshrule"
	"testing"
)

func TestGuardSurvivesMissingTUNAndProtectsBothIPFamilies(t *testing.T) {
	apps := []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}
	for _, luid := range []uint64{0, 1234} {
		rules, err := Plan(apps, luid)
		if err != nil {
			t.Fatal(err)
		}
		if len(rules) != 6 {
			t.Fatal(rules)
		}
		if rules[0].TUN != luid || rules[0].IPv6 || rules[0].Path != apps[0].Paths[0] {
			t.Fatal(rules[0])
		}
		if !rules[1].IPv6 || rules[1].TUN != 0 {
			t.Fatal("IPv6 must remain blocked even with TUN", rules[1])
		}
		if rules[4].Port != 853 || rules[4].TUN != luid || rules[5].Port != 853 || !rules[5].IPv6 {
			t.Fatal("DoT/DoQ bypass", rules)
		}
		if !rules[2].DNS || rules[2].TUN != luid || !rules[3].DNS || !rules[3].IPv6 {
			t.Fatal("missing DNS protection", rules)
		}
	}
}

func TestDisableGuardAndRejectInvalidConfiguration(t *testing.T) {
	if rules, err := Plan(nil, 0); err != nil || len(rules) != 0 {
		t.Fatal(rules, err)
	}
	if _, err := Plan([]meshrule.ApplicationPolicy{{ID: "codex"}}, 0); err == nil {
		t.Fatal("invalid policy would remove existing filters")
	}
}

func TestIndependentDNSHasPersistentBothFamilyRulesWithoutApplications(t *testing.T) {
	for _, tun := range []uint64{0, 1234} {
		rules, err := PlanWithDNS(nil, tun, true)
		if err != nil || len(rules) != 4 {
			t.Fatal(rules, err)
		}
		if !rules[0].DNS || rules[0].TUN != tun || !rules[1].DNS || !rules[1].IPv6 || rules[2].Port != 853 || rules[2].TUN != tun || rules[3].Port != 853 || !rules[3].IPv6 {
			t.Fatal(rules)
		}
	}
	if rules, err := PlanWithDNS(nil, 0, false); err != nil || len(rules) != 0 {
		t.Fatal(rules, err)
	}
	apps := []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}
	if rules, err := PlanWithDNS(apps, 0, false); err != nil || len(rules) != 6 {
		t.Fatal("applications must retain DNS", rules, err)
	}
}

func TestDelegationKeepsOnlyApplicationGuardsAndScopesDNSBypass(t *testing.T) {
	apps := []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}
	rules, err := PlanApplications(apps, 1234)
	if err != nil || len(rules) != 2 || rules[0].TUN != 1234 || !rules[1].IPv6 {
		t.Fatal(rules, err)
	}
	guarded, _ := PlanWithDNS(apps, 5, true)
	guarded = WithDNSBypass(guarded, `C:\Clash\verge-mihomo.exe`)
	if guarded[0].ExceptPath != "" || guarded[1].ExceptPath != "" {
		t.Fatal("application guards weakened")
	}
	for _, rule := range guarded[2:] {
		if rule.ExceptPath != `C:\Clash\verge-mihomo.exe` {
			t.Fatal(rule)
		}
	}
}
