package meshdesk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"pinming-remote/internal/access"
	"pinming-remote/internal/meshagent"
)

func routeCachePath() string { return filepath.Join(dataDir(), "route-cache.bin") }
func (p *winPlatform) LoadRouteCache() (meshagent.RouteCache, error) {
	var value meshagent.RouteCache
	raw, err := os.ReadFile(routeCachePath())
	if err != nil {
		return value, err
	}
	plain, err := access.Unprotect(raw)
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(plain, &value)
	return value, err
}
func (p *winPlatform) SaveRouteCache(value meshagent.RouteCache) error {
	plain, err := json.Marshal(value)
	if err != nil {
		return err
	}
	raw, err := access.Protect(plain)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dataDir(), 0700); err != nil {
		return err
	}
	tmp := routeCachePath() + ".tmp"
	if err = os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, routeCachePath())
}
func (p *winPlatform) ClearRouteCache() { _ = os.Remove(routeCachePath()) }
