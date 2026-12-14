// Package meshtransport keeps ZeroTier transport endpoints outside XT's TUN.
// It owns only temporary public IPv4 host routes recorded in its journal.
package meshtransport

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
)

const routeMetric uint32 = 1
const netManagement uint32 = 3
const maxAddresses = 4096

var errAlreadyExists = errors.New("route already exists")

// Route includes the full identity and attributes checked before deletion.
type Route struct {
	Prefix         string `json:"prefix"`
	Gateway        string `json:"gateway"`
	InterfaceIndex uint32 `json:"interfaceIndex"`
	InterfaceLUID  uint64 `json:"interfaceLuid"`
	Metric         uint32 `json:"metric"`
	Protocol       uint32 `json:"protocol"`
}

type adapter struct {
	Index    uint32
	LUID     uint64
	Name     string
	Metric   uint32
	Up       bool
	Physical bool
}

type networkSnapshot struct {
	Routes   []Route
	Adapters []adapter
}
type backend interface {
	Snapshot() (networkSnapshot, error)
	Add(Route) error
	DeleteExact(Route) error
	Best(string) (Route, error)
}

type journal struct {
	Version   int      `json:"version"`
	Addresses []string `json:"addresses"`
	Owned     []Route  `json:"owned"`
}

// NeedsExcludeError means an equally specific virtual route still wins.
// The caller can include these addresses in its next TUN exclude configuration;
// it must not delete the competing route or clear this manager's journal.
type NeedsExcludeError struct{ Addresses []string }

func (e *NeedsExcludeError) Error() string {
	return "ZeroTier 传输地址仍进入虚拟网卡，需要更新 TUN 排除项：" + strings.Join(e.Addresses, ", ")
}

type Manager struct {
	mu     sync.Mutex
	path   string
	system backend
	state  journal
}

func New(path string) (*Manager, error) { return newManager(path, newBackend()) }
func newManager(path string, system backend) (*Manager, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("传输旁路记录路径为空")
	}
	m := &Manager{path: path, system: system, state: journal{Version: 1}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取传输旁路记录：%w", err)
	}
	if len(b) > 2*1024*1024 {
		return nil, errors.New("传输旁路记录过大")
	}
	if err = json.Unmarshal(b, &m.state); err != nil {
		return nil, fmt.Errorf("传输旁路记录损坏：%w", err)
	}
	if m.state.Version != 1 || len(m.state.Addresses) > maxAddresses || len(m.state.Owned) > maxAddresses*2 {
		return nil, errors.New("传输旁路记录版本或条目数无效")
	}
	for _, ip := range m.state.Addresses {
		if !publicIPv4(ip) {
			return nil, errors.New("传输旁路记录包含非公网地址")
		}
	}
	for _, r := range m.state.Owned {
		if !validOwned(r) {
			return nil, errors.New("传输旁路记录包含非本助手路由")
		}
	}
	m.state.Addresses = unique(m.state.Addresses)
	return m, nil
}

func (m *Manager) Addresses() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.state.Addresses...)
}
func (m *Manager) Owned() []Route {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Route(nil), m.state.Owned...)
}

// Sync retains known endpoints for the current session. An empty/failed CLI
// snapshot never removes a functioning transport route. Additions and exact
// verification complete before old physical-gateway routes are removed.
func (m *Manager) Sync(ips []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := append([]string(nil), m.state.Addresses...)
	for _, ip := range ips {
		if publicIPv4(ip) {
			next = append(next, ip)
		}
	}
	next = unique(next)
	if len(next) > maxAddresses {
		return errors.New("ZeroTier 传输地址过多，保留已有旁路")
	}
	if len(next) == 0 {
		return errors.New("尚未发现 ZeroTier 公网传输地址，未开启传输旁路")
	}
	snap, err := m.system.Snapshot()
	if err != nil {
		return err
	}
	gw, err := physicalDefault(snap)
	if err != nil {
		return err
	}
	if !slices.Equal(m.state.Addresses, next) {
		m.state.Addresses = next
		if err = m.save(); err != nil {
			return err
		}
	}
	wanted := make(map[Route]bool)
	for _, ip := range next {
		r := Route{ip + "/32", gw.Gateway, gw.InterfaceIndex, gw.InterfaceLUID, routeMetric, netManagement}
		wanted[r] = true
		if containsRoute(snap.Routes, r) {
			continue
		}
		// Respect existing host routes on this physical interface. A differing
		// gateway/metric may be deliberate policy; never replace or adopt it.
		for _, old := range snap.Routes {
			if old.Prefix == r.Prefix && !containsRoute(m.state.Owned, old) && !xtTUNRoute(snap, old) {
				return fmt.Errorf("公网地址 %s 已有其他程序的物理主机路由，保留原配置", ip)
			}
		}
		alreadyOwned := containsRoute(m.state.Owned, r)
		if !alreadyOwned {
			m.state.Owned = append(m.state.Owned, r)
			// Write-ahead ownership makes a successfully added route recoverable
			// even if the process exits before its next iteration.
			if err = m.save(); err != nil {
				m.state.Owned = removeRoute(m.state.Owned, r)
				return err
			}
		}
		if err = m.system.Add(r); err != nil {
			if !alreadyOwned {
				m.state.Owned = removeRoute(m.state.Owned, r)
			}
			saveErr := m.save()
			return errors.Join(fmt.Errorf("添加 ZeroTier 传输旁路 %s：%w", ip, err), saveErr)
		}
		snap.Routes = append(snap.Routes, r)
	}
	// Verify OS selection rather than assuming /32 wins over all TUN routes.
	var excludes []string
	for _, ip := range next {
		best, e := m.system.Best(ip)
		if e != nil {
			return fmt.Errorf("验证 ZeroTier 传输路径 %s：%w", ip, e)
		}
		if best.InterfaceLUID != gw.InterfaceLUID || best.Gateway != gw.Gateway {
			// A previously owned physical route may still win while both WAN
			// paths coexist. Its replacement was installed above; remove only
			// that old owned row, then verify again below.
			if containsRoute(m.state.Owned, best) && !wanted[best] {
				continue
			}
			excludes = append(excludes, ip)
		}
	}
	if len(excludes) > 0 {
		return &NeedsExcludeError{excludes}
	}
	// A WAN change is a two-phase transition: replacement routes already
	// exist before previous owned rows are removed.
	removedOld := false
	for _, old := range append([]Route(nil), m.state.Owned...) {
		if wanted[old] {
			continue
		}
		if err = m.system.DeleteExact(old); err != nil {
			return fmt.Errorf("清理旧传输旁路：%w", err)
		}
		m.state.Owned = removeRoute(m.state.Owned, old)
		removedOld = true
		if err = m.save(); err != nil {
			return err
		}
	}
	if removedOld {
		for _, ip := range next {
			best, e := m.system.Best(ip)
			if e != nil {
				return fmt.Errorf("验证切换后的传输路径 %s：%w", ip, e)
			}
			if best.InterfaceLUID != gw.InterfaceLUID || best.Gateway != gw.Gateway {
				excludes = append(excludes, ip)
			}
		}
		if len(excludes) > 0 {
			return &NeedsExcludeError{excludes}
		}
	}
	return nil
}

// Clear must be called after the TUN has stopped. Modified or absent routes
// are left untouched. Failed deletions remain journaled for a later retry.
func (m *Manager) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var failures []error
	for _, r := range append([]Route(nil), m.state.Owned...) {
		if err := m.system.DeleteExact(r); err != nil {
			failures = append(failures, err)
			continue
		}
		m.state.Owned = removeRoute(m.state.Owned, r)
		if err := m.save(); err != nil {
			return errors.Join(append(failures, err)...)
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	m.state.Addresses = nil
	err := os.Remove(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func xtTUNRoute(s networkSnapshot, r Route) bool {
	for _, a := range s.Adapters {
		if a.LUID == r.InterfaceLUID && strings.EqualFold(a.Name, "XTMesh") && !a.Physical {
			return true
		}
	}
	return false
}

func (m *Manager) save() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(m.path), ".transport-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replaceFile(name, m.path)
}

func physicalDefault(s networkSnapshot) (Route, error) {
	var best Route
	var score uint64 = ^uint64(0)
	for _, r := range s.Routes {
		if r.Prefix != "0.0.0.0/0" || r.Gateway == "0.0.0.0" {
			continue
		}
		for _, a := range s.Adapters {
			if a.LUID != r.InterfaceLUID || !a.Up || !a.Physical {
				continue
			}
			n := uint64(r.Metric) + uint64(a.Metric)
			if n < score || (n == score && a.Index < best.InterfaceIndex) {
				best = r
				score = n
			}
		}
	}
	if best.InterfaceLUID == 0 {
		return Route{}, errors.New("找不到已连接的物理网卡默认网关，保留已有 ZeroTier 旁路")
	}
	return best, nil
}

func validOwned(r Route) bool {
	p, e := netip.ParsePrefix(r.Prefix)
	g, ge := netip.ParseAddr(r.Gateway)
	return e == nil && p.Bits() == 32 && publicIPv4(p.Addr().String()) && ge == nil && g.Is4() && !g.IsUnspecified() && !g.IsMulticast() && r.InterfaceIndex > 0 && r.InterfaceLUID > 0 && r.Metric == routeMetric && r.Protocol == netManagement
}
func containsRoute(rows []Route, r Route) bool {
	for _, x := range rows {
		if x == r {
			return true
		}
	}
	return false
}
func removeRoute(rows []Route, r Route) []Route {
	out := make([]Route, 0, len(rows))
	for _, x := range rows {
		if x != r {
			out = append(out, x)
		}
	}
	return out
}
func unique(in []string) []string {
	m := map[string]bool{}
	for _, s := range in {
		m[s] = true
	}
	out := make([]string, 0, len(m))
	for s := range m {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
func publicIPv4(s string) bool {
	a, e := netip.ParseAddr(s)
	if e != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	b := a.As4()
	return b[0] != 0 && b[0] < 224 && !(b[0] == 100 && b[1]&0xc0 == 64) && !(b[0] == 198 && (b[1] == 18 || b[1] == 19))
}

// ParseEndpoints accepts native CLI JSON, tolerating a leading status line.
// Peers with no paths are normal; Moon stable endpoints provide bootstrap.
func ParseEndpoints(peers, moons string) []string {
	var rawPeers []struct {
		Paths []struct {
			Address string `json:"address"`
		} `json:"paths"`
	}
	var rawMoons []struct {
		Roots []struct {
			StableEndpoints []string `json:"stableEndpoints"`
		} `json:"roots"`
	}
	var ips []string
	add := func(value string) {
		host := value
		if i := strings.LastIndex(host, "/"); i >= 0 {
			host = host[:i]
		}
		if publicIPv4(host) {
			ips = append(ips, host)
		}
	}
	if i := strings.Index(peers, "["); i >= 0 && json.Unmarshal([]byte(peers[i:]), &rawPeers) == nil {
		for _, p := range rawPeers {
			for _, path := range p.Paths {
				add(path.Address)
			}
		}
	}
	if i := strings.Index(moons, "["); i >= 0 && json.Unmarshal([]byte(moons[i:]), &rawMoons) == nil {
		for _, m := range rawMoons {
			for _, root := range m.Roots {
				for _, ep := range root.StableEndpoints {
					add(ep)
				}
			}
		}
	}
	return unique(ips)
}
