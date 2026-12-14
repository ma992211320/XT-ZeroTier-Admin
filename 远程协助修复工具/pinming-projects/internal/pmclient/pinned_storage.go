package pmclient

import (
	"context"
	"slices"
)

// PinnedStorage keeps background work on one storage endpoint when the UI switches servers.
func (c *Client) PinnedStorage(ctx context.Context, key string) *Client {
	c.cfgMu.Lock()
	if key == "" || c.serverKeyLocked() != key {
		c.cfgMu.Unlock()
		return nil
	}
	cfg := &Config{
		Host: c.cfg.Host, Port: c.cfg.Port, InstallID: c.cfg.InstallID,
		DeviceID: c.cfg.DeviceID, Secret: c.cfg.Secret,
	}
	c.route.mu.RLock()
	lan := c.route.host
	c.route.mu.RUnlock()
	c.cfgMu.Unlock()

	server := KnownServer{Host: cfg.Host, Port: cfg.Port, InstallID: cfg.InstallID}
	if c.session != nil {
		c.session.routeMu.Lock()
		server.BackupHosts = slices.Clone(c.session.backupHosts)
		c.session.routeMu.Unlock()
	}
	bnd := NewSession(cfg, server, nil)
	if lan != "" && bnd.proveLAN(ctx, lan) == nil {
		bnd.route.host = lan
	}
	return bnd
}

// CloseIdleConnections releases the connections created for a background job.
func (c *Client) CloseIdleConnections() {
	c.transport.CloseIdleConnections()
	if c.session != nil {
		c.session.routeMu.Lock()
		defer c.session.routeMu.Unlock()
		if c.session.hot != nil {
			c.session.hot.closeIdle()
		}
	}
}
