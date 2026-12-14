package pmclient

import (
	"context"
	"net"
	"slices"
	"strconv"
	"time"
)

const alternateDialWait = 1200 * time.Millisecond

// dialStorageAlternatives selects a reachable address before any request body
// or credentials are sent. A request that was already sent is not replayed.
func (c *Client) dialStorageAlternatives(ctx context.Context, d *net.Dialer, network, primary string, probe *ConnectionProbe) (net.Conn, error) {
	s := c.session
	s.routeMu.Lock()
	backups := slices.Clone(s.backupHosts)
	preferred := s.lastHost
	s.routeMu.Unlock()
	if len(backups) == 0 {
		return c.dialStorage(ctx, d, network, primary, "zt", probe)
	}

	hosts := append([]string{c.cfg.Host}, backups...)
	if i := slices.Index(hosts, preferred); i > 0 {
		copy(hosts[1:i+1], hosts[:i])
		hosts[0] = preferred
	}
	port := strconv.Itoa(c.cfg.Port)
	var lastErr error
	for i, host := range hosts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		attempt, cancel := ctx, func() {}
		if i < len(hosts)-1 {
			attempt, cancel = context.WithTimeout(ctx, alternateDialWait)
		}
		err := c.verifyStorageAddress(attempt, host, c.cfg.Port)
		var conn net.Conn
		if err == nil {
			conn, err = dialConnectionProbe(attempt, d, network, net.JoinHostPort(host, port), "zt", probe)
		}
		cancel()
		if err == nil {
			s.routeMu.Lock()
			s.lastHost = host
			s.routeMu.Unlock()
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}
