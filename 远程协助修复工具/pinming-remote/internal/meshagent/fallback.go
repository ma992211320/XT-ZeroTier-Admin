package meshagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"pinming-remote/internal/meshrule"
	"reflect"
	"sort"
	"time"
)

const FallbackCacheAge = 5 * time.Minute

type RouteCache struct {
	Routes    []Route   `json:"routes"`
	At        time.Time `json:"at"`
	TokenHash string    `json:"tokenHash"`
	Node      string    `json:"node"`
	Networks  []string  `json:"networks"`
}

func routeTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func cacheIdentity(token, node string, nets []string) RouteCache {
	networks := append([]string(nil), nets...)
	sort.Strings(networks)
	return RouteCache{TokenHash: routeTokenHash(token), Node: node, Networks: networks}
}
func (c RouteCache) Matches(token, node string, nets []string, now time.Time) bool {
	identity := cacheIdentity(token, node, nets)
	age := now.Sub(c.At)
	return token != "" && node != "" && c.TokenHash == identity.TokenHash && c.Node == node && reflect.DeepEqual(c.Networks, identity.Networks) && age >= 0 && age <= FallbackCacheAge
}

type routeStore interface {
	LoadRouteCache() (RouteCache, error)
	SaveRouteCache(RouteCache) error
	ClearRouteCache()
}

func (a *Agent) rememberRoutes(token, node string, nets []string, routes []Route) {
	c := cacheIdentity(token, node, nets)
	c.At = a.now()
	c.Routes = routes
	a.fallbackCache = c
	if store, ok := a.P.(routeStore); ok {
		if err := store.SaveRouteCache(c); err != nil {
			a.P.Log("保存备用出口缓存失败：" + err.Error())
		}
	}
}

// WarmRoutes refreshes control data without applying routes or consuming remote
// commands while Clash owns networking. Transport failure keeps a short-lived,
// authenticated, identity-bound snapshot; an explicit empty response revokes it.
func (a *Agent) WarmRoutes(force bool) error {
	token := a.P.Token()
	node, nets := a.P.ZeroTier()
	now := a.now()
	if token == "" || node == "" || len(nets) == 0 {
		return fmt.Errorf("登录或 ZeroTier 网络未就绪")
	}
	if !force && now.Sub(a.lastWarmAttempt) < 30*time.Second && a.fallbackCache.Matches(token, node, nets, now) {
		return nil
	}
	a.lastWarmAttempt = now
	cfg, err := a.API.FetchConfig(token, node, nets, nil)
	if err == nil {
		a.cached = cfg.Routes
		a.ztNode, a.ztNets = node, nets
		a.rememberRoutes(token, node, nets, cfg.Routes)
		return nil
	}
	if IsCode(err, "TOKEN_INVALID") {
		a.cached = nil
		a.fallbackCache = RouteCache{}
		if store, ok := a.P.(routeStore); ok {
			store.ClearRouteCache()
		}
		return err
	}
	if !a.fallbackCache.Matches(token, node, nets, now) {
		if store, ok := a.P.(routeStore); ok {
			cached, e := store.LoadRouteCache()
			if e == nil && cached.Matches(token, node, nets, now) {
				a.fallbackCache = cached
			}
		}
	}
	if a.fallbackCache.Matches(token, node, nets, now) {
		a.cached = a.fallbackCache.Routes
		a.ztNode, a.ztNets = node, nets
		return nil
	}
	return fmt.Errorf("无法取得有效备用出口配置：%w", err)
}
func (a *Agent) PrepareFallback() (Route, error) {
	if err := a.WarmRoutes(true); err != nil {
		return Route{}, err
	}
	token := a.P.Token()
	node, nets := a.P.ZeroTier()
	if !a.fallbackCache.Matches(token, node, nets, a.now()) {
		return Route{}, fmt.Errorf("备用出口配置已过期或身份/网络变化")
	}
	for _, route := range a.fallbackCache.Routes {
		if route.ExitID > 0 && contains(nets, route.NetworkID) && net.ParseIP(route.Gateway).To4() != nil && a.P.Ping(route.Gateway) {
			return route, nil
		}
	}
	return Route{}, fmt.Errorf("没有已选择且可达的 ZeroTier 备用出口，未暂停 Clash")
}

// ActivatePrepared does not fetch the control API in the handoff's critical
// section. Its prepared route must still match the authorized snapshot.
func (a *Agent) ActivatePrepared(route Route) error {
	token := a.P.Token()
	node, nets := a.P.ZeroTier()
	if !a.fallbackCache.Matches(token, node, nets, a.now()) {
		return fmt.Errorf("准备的出口配置失效")
	}
	raw, _ := json.Marshal(route)
	found := false
	for _, r := range a.fallbackCache.Routes {
		other, _ := json.Marshal(r)
		if string(raw) == string(other) {
			found = true
		}
	}
	if !found || !contains(nets, route.NetworkID) || !a.P.Ping(route.Gateway) {
		return fmt.Errorf("准备的出口已变化或不可达")
	}
	rules := a.rulesFor(route)
	if rules.Mode != meshrule.ModeGlobal {
		return a.applyCore(route, rules)
	}
	a.stopCore()
	return a.setGlobal(&route, "")
}

// FallbackConfigured describes only a current selected configuration; gateway,
// core, DNS and HTTPS readiness are still checked during the transaction.
func (a *Agent) FallbackConfigured() bool {
	if !a.fallbackCache.Matches(a.P.Token(), a.ztNode, a.ztNets, a.now()) {
		return false
	}
	for _, route := range a.fallbackCache.Routes {
		if route.ExitID > 0 && contains(a.ztNets, route.NetworkID) && net.ParseIP(route.Gateway).To4() != nil {
			return true
		}
	}
	return false
}
