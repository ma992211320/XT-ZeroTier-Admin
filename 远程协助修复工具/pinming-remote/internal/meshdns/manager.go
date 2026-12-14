// Package meshdns journals reversible Windows DNS and browser policy changes.
package meshdns

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"pinming-remote/internal/meshtunaddr"
	"reflect"
)

var ErrNoJournal = errors.New("no DNS journal")

const LocalResolver = "127.0.0.1"

type Adapter struct {
	SkipManage  bool     `json:"skipManage,omitempty"`
	IPv6Servers []string `json:"ipv6Servers,omitempty"`
	Restoring   bool     `json:"restoring,omitempty"`
	ID          string   `json:"id"`
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	Servers     []string `json:"servers"`
	DHCP        bool     `json:"dhcp"`
	Active      bool     `json:"active"`
}
type Value struct {
	Exists bool   `json:"exists"`
	Kind   uint32 `json:"kind"`
	Text   string `json:"text,omitempty"`
	Number uint32 `json:"number,omitempty"`
}
type Policy struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Target Value  `json:"target"`
}
type SavedPolicy struct {
	Policy Policy `json:"policy"`
	Before Value  `json:"before"`
}
type Journal struct {
	Resolvers  []string      `json:"resolvers,omitempty"`
	NeedsFlush bool          `json:"needsFlush"`
	Version    int           `json:"version"`
	Adapters   []Adapter     `json:"adapters"`
	Policies   []SavedPolicy `json:"policies"`
}
type Backend interface {
	Adapters() ([]Adapter, error)
	SetDNS(Adapter, []string, bool) error
	ReadPolicy(Policy) (Value, error)
	WritePolicy(Policy, Value) error
	Flush() error
}
type Store interface {
	Load() (Journal, error)
	Save(Journal) error
	Clear() error
}
type Manager struct {
	Resolver string
	System   Backend
	Store    Store
}

func BrowserPolicies() []Policy {
	// Firefox's Preferences policy is a JSON document in REG_MULTI_SZ. Keep
	// the string boundaries in the journal so recovery can restore it exactly.
	ff, _ := json.Marshal([]string{`{"media.peerconnection.enabled":{"Value":false,"Status":"locked"}}`})
	return []Policy{
		{`SOFTWARE\Policies\Google\Chrome`, "DnsOverHttpsMode", Value{Exists: true, Kind: 1, Text: "off"}},
		{`SOFTWARE\Policies\Microsoft\Edge`, "DnsOverHttpsMode", Value{Exists: true, Kind: 1, Text: "off"}},
		{`SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS`, "Enabled", Value{Exists: true, Kind: 4, Number: 0}},
		{`SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS`, "Locked", Value{Exists: true, Kind: 4, Number: 1}},
		{`SOFTWARE\Policies\Google\Chrome`, "WebRtcIPHandling", Value{Exists: true, Kind: 1, Text: "disable_non_proxied_udp"}},
		{`SOFTWARE\Policies\Microsoft\Edge`, "WebRtcLocalhostIpHandling", Value{Exists: true, Kind: 1, Text: "disable_non_proxied_udp"}},
		{`SOFTWARE\Policies\Mozilla\Firefox`, "Preferences", Value{Exists: true, Kind: 7, Text: string(ff)}},
	}
}
func Local(a Adapter) bool { return len(a.Servers) == 1 && a.Servers[0] == LocalResolver && !a.DHCP }
func (m Manager) resolver() string {
	if m.Resolver != "" {
		return m.Resolver
	}
	return LocalResolver
}
func IsManagedResolver(ip string) bool { return ip == LocalResolver || meshtunaddr.IsDNSPeer(ip) }
func (m Manager) local(a Adapter) bool {
	return !a.DHCP && len(a.Servers) == 1 && a.Servers[0] == m.resolver()
}
func owned(a Adapter, j Journal) bool {
	if a.DHCP || len(a.Servers) != 1 {
		return false
	}
	if Local(a) {
		return true
	}
	for _, target := range j.Resolvers {
		if a.Servers[0] == target {
			return true
		}
	}
	return false
}
func (m Manager) load() (Journal, error) {
	j, err := m.Store.Load()
	if errors.Is(err, ErrNoJournal) {
		return Journal{Version: 1}, nil
	}
	if err != nil {
		return j, err
	}
	if j.Version != 1 {
		return j, fmt.Errorf("unsupported DNS journal version")
	}
	for _, resolver := range j.Resolvers {
		if !IsManagedResolver(resolver) {
			return j, fmt.Errorf("DNS 恢复记录包含非 XT 解析入口")
		}
	}
	// The UI profile is user-writable. Never let a tampered recovery file turn
	// the elevated watcher into an arbitrary registry writer.
	allowed := map[string]Policy{}
	for _, p := range BrowserPolicies() {
		allowed[p.Key+"/"+p.Name] = p
	}
	seen := map[string]bool{}
	for _, saved := range j.Policies {
		key := saved.Policy.Key + "/" + saved.Policy.Name
		p, ok := allowed[key]
		if !ok || seen[key] || saved.Policy != p || (saved.Before.Exists && saved.Before.Kind != p.Target.Kind) {
			return j, fmt.Errorf("DNS 恢复记录包含无效的浏览器策略")
		}
		if p.Target.Kind == 7 && saved.Before.Exists && saved.Before != p.Target {
			return j, fmt.Errorf("DNS 恢复记录包含非 XT 管理的 Firefox Preferences")
		}
		seen[key] = true
	}
	seen = map[string]bool{}
	for _, a := range j.Adapters {
		if a.ID == "" || seen[a.ID] || (!a.DHCP && len(a.Servers) == 0) {
			return j, fmt.Errorf("DNS 恢复记录包含无效的网卡配置")
		}
		seen[a.ID] = true
		for _, ip := range a.Servers {
			if net.ParseIP(ip).To4() == nil {
				return j, fmt.Errorf("DNS 恢复记录包含无效 DNS 地址")
			}
		}
	}
	return j, nil
}

// Ensure saves every original value before the first side effect. Repeated calls
// preserve the original snapshot, and include newly connected adapters.
func (m Manager) Ensure() error {
	if !IsManagedResolver(m.resolver()) {
		return fmt.Errorf("无效的 XT DNS 入口")
	}
	j, err := m.load()
	if err != nil {
		return err
	}
	if checker, ok := m.System.(interface{ CheckBrowserOverrides() error }); ok {
		if err = checker.CheckBrowserOverrides(); err != nil {
			return err
		}
	}
	adapters, err := m.System.Adapters()
	if err != nil {
		return err
	}
	values := map[string]Value{}
	for _, p := range BrowserPolicies() {
		v, e := m.System.ReadPolicy(p)
		if e != nil {
			return e
		}
		if v.Exists && v != p.Target {
			return fmt.Errorf("浏览器策略冲突：%s/%s；保留现有组织策略", p.Key, p.Name)
		}
		values[p.Key+p.Name] = v
	}
	dirty := false
	foundResolver := false
	for _, ip := range j.Resolvers {
		if ip == m.resolver() {
			foundResolver = true
		}
	}
	if !foundResolver {
		j.Resolvers = append(j.Resolvers, m.resolver())
		dirty = true
	}
	for _, a := range adapters {
		if a.Active && !a.SkipManage {
			found := false
			for _, saved := range j.Adapters {
				if saved.ID == a.ID {
					found = true
					break
				}
			}
			if !found {
				if len(a.Servers) == 1 && IsManagedResolver(a.Servers[0]) && !a.DHCP {
					return fmt.Errorf("网卡 %s 指向旧 XT DNS，但没有原始恢复记录，未覆盖原设置", a.Name)
				}
				j.Adapters = append(j.Adapters, a)
				dirty = true
			}
		}
	}
	for _, p := range BrowserPolicies() {
		found := false
		for _, saved := range j.Policies {
			if saved.Policy.Key == p.Key && saved.Policy.Name == p.Name {
				found = true
				break
			}
		}
		if !found {
			j.Policies = append(j.Policies, SavedPolicy{Policy: p, Before: values[p.Key+p.Name]})
			dirty = true
		}
	}
	pending := false
	for _, p := range BrowserPolicies() {
		if values[p.Key+p.Name] != p.Target {
			pending = true
		}
	}
	for _, a := range adapters {
		if a.Active && !a.SkipManage && !m.local(a) {
			pending = true
		}
	}
	if pending {
		j.NeedsFlush = true
		dirty = true
	}
	if dirty {
		if err = m.Store.Save(j); err != nil {
			return err
		}
	}
	for _, p := range BrowserPolicies() {
		if values[p.Key+p.Name] != p.Target {
			if err = m.System.WritePolicy(p, p.Target); err != nil {
				return err
			}
		}
	}
	for _, a := range adapters {
		if a.Active && !a.SkipManage && !m.local(a) {
			if err = m.System.SetDNS(a, []string{m.resolver()}, false); err != nil {
				return err
			}
		}
	}
	// Verify actual state instead of assuming successful commands applied settings.
	current, err := m.System.Adapters()
	if err != nil {
		return err
	}
	for _, a := range current {
		if a.Active && !a.SkipManage && !m.local(a) {
			return fmt.Errorf("网卡 %s DNS 未接管", a.Name)
		}
	}
	for _, p := range BrowserPolicies() {
		v, e := m.System.ReadPolicy(p)
		if e != nil {
			return e
		}
		if v != p.Target {
			return fmt.Errorf("浏览器策略未生效：%s", p.Key)
		}
	}
	if j.NeedsFlush {
		if err = m.System.Flush(); err != nil {
			return err
		}
		j.NeedsFlush = false
		return m.Store.Save(j)
	}
	return nil
}

// Restore only reverts values still owned by XT. Changes by a user or another
// administrator are left untouched. Missing adapters retain their recovery data.
func (m Manager) Restore() error {
	j, err := m.load()
	if err != nil {
		return err
	}
	if len(j.Adapters) == 0 && len(j.Policies) == 0 {
		return nil
	}
	current, err := m.System.Adapters()
	if err != nil {
		return err
	}

	pending := []Adapter{}
	// Work through the complete snapshot. A removed TUN must not strand physical
	// adapter DNS or browser policies behind the first missing entry.
	for i := 0; i < len(j.Adapters); {
		saved := j.Adapters[i]
		var actual *Adapter
		for k := range current {
			if current[k].ID == saved.ID {
				actual = &current[k]
				break
			}
		}
		if actual == nil {
			if backend, ok := m.System.(interface {
				RestoreMissing(Adapter, []string) (bool, error)
			}); ok {
				restored, e := backend.RestoreMissing(saved, j.Resolvers)
				if e != nil {
					return e
				}
				if restored {
					if err = m.System.Flush(); err != nil {
						return err
					}
					j.Adapters = append(j.Adapters[:i], j.Adapters[i+1:]...)
					if err = m.Store.Save(j); err != nil {
						return err
					}
					continue
				}
			}
			pending = append(pending, saved)
			i++
			continue
		}
		if owned(*actual, j) || saved.Restoring {
			j.Adapters[i].Restoring = true
			if err = m.Store.Save(j); err != nil {
				return err
			}
			if err = m.System.SetDNS(*actual, saved.Servers, saved.DHCP); err != nil {
				return err
			}
		}
		if err = m.System.Flush(); err != nil {
			return err
		}
		j.Adapters = append(j.Adapters[:i], j.Adapters[i+1:]...)
		if err = m.Store.Save(j); err != nil {
			return err
		}
	}
	for len(j.Policies) > 0 {
		saved := j.Policies[0]
		v, e := m.System.ReadPolicy(saved.Policy)
		if e != nil {
			return e
		}
		if reflect.DeepEqual(v, saved.Policy.Target) {
			if err = m.System.WritePolicy(saved.Policy, saved.Before); err != nil {
				return err
			}
		}
		j.Policies = j.Policies[1:]
		if err = m.Store.Save(j); err != nil {
			return err
		}
	}
	if len(pending) > 0 {
		return &PendingRecoveryError{Adapters: pending}
	}
	return m.Store.Clear()
}

// PendingRecoveryError reports only absent interfaces after all available
// interfaces and browser policies have been restored. Callers can release XT
// filters and run the core while retaining this recovery journal for reconnection.
type PendingRecoveryError struct{ Adapters []Adapter }

func (e *PendingRecoveryError) Error() string {
	return fmt.Sprintf("%d 个已移除网卡的 DNS 恢复已延期，现有网卡和浏览器策略已处理，恢复记录保留", len(e.Adapters))
}
