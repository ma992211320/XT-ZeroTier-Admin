// Package meshguard owns only XT's persistent WFP sublayer. Closing the watcher
// does not remove filters: only explicitly disabling application protection does.
package meshguard

import "pinming-remote/internal/meshrule"

type Rule struct {
	ExceptPath string
	Path       string
	IPv6       bool
	DNS        bool
	Port       uint16
	TUN        uint64
}

func Plan(apps []meshrule.ApplicationPolicy, tun uint64) ([]Rule, error) {
	return PlanWithDNS(apps, tun, len(apps) > 0)
}

func PlanWithDNS(apps []meshrule.ApplicationPolicy, tun uint64, dnsProtection bool) ([]Rule, error) {
	if err := meshrule.ValidateApplications(apps); err != nil {
		return nil, err
	}
	if len(apps) == 0 && !dnsProtection {
		return nil, nil
	}
	var rules []Rule
	seen := map[string]bool{}
	for _, app := range apps {
		for _, path := range app.Paths {
			if seen[path] {
				continue
			}
			seen[path] = true
			rules = append(rules, Rule{Path: path, TUN: tun}, Rule{Path: path, IPv6: true})
		}
	}
	// System DNS is shared by processes. Block external plaintext DNS globally;
	// localhost remains available and mihomo uses exit-bound numeric DoH endpoints.
	rules = append(rules, Rule{DNS: true, TUN: tun}, Rule{DNS: true, IPv6: true}, Rule{Port: 853, TUN: tun}, Rule{Port: 853, IPv6: true})
	return rules, nil
}

// PlanApplications delegates only app routes to another verified TUN; shared DNS
// belongs to its owner. With no TUN, only loopback proxies are accessible.
func PlanApplications(apps []meshrule.ApplicationPolicy, tun uint64) ([]Rule, error) {
	rules, err := PlanWithDNS(apps, tun, false)
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, nil
	}
	return rules[:len(rules)-4], nil
}
func WithDNSBypass(rules []Rule, path string) []Rule {
	for i := range rules {
		if rules[i].Path == "" && (rules[i].DNS || rules[i].Port == 853) {
			rules[i].ExceptPath = path
		}
	}
	return rules
}
