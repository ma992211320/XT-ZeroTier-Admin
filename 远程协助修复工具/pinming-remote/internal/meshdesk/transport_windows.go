package meshdesk

import (
	"errors"
	"fmt"
	"path/filepath"

	"pinming-remote/internal/meshtransport"
	"pinming-remote/internal/winsys"
)

func transportPath() string { return filepath.Join(dataDir(), "transport-routes.json") }

func (p *winPlatform) loadTransport() error {
	if p.transport != nil {
		return nil
	}
	m, err := meshtransport.New(transportPath())
	if err != nil {
		return err
	}
	p.transport = m
	return nil
}

func (p *winPlatform) prepareTransport() error {
	if err := p.loadTransport(); err != nil {
		return err
	}
	// Use every locally learned physical path and every signed Moon endpoint,
	// not only the currently preferred path. This also protects relay bootstrap
	// while a newly joined router still has no direct peer path.
	endpoints := meshtransport.ParseEndpoints(winsys.RunZeroTierCli("-j", "listpeers"),
		winsys.RunZeroTierCli("-j", "listmoons"))
	if len(endpoints) == 0 && len(p.transport.Addresses()) == 0 {
		return errors.New("未读到 ZeroTier 公网连接地址，暂不启用分流，请稍后重试")
	}
	before := len(p.transport.Owned())
	err := p.transport.Sync(endpoints)
	var conflict *meshtransport.NeedsExcludeError
	if errors.As(err, &conflict) && p.core.running() {
		// Rare case: the core's split-route calculation made the newly learned
		// address an equally specific /32. Keep all escape routes and rebuild
		// the core once with the updated exclusion seed; never delete TUN's row.
		watchLog("新的 ZeroTier 地址与分流路由重叠，更新排除范围")
		p.markDNSOffline()
		if stopErr := p.core.stopProcess(); stopErr != nil {
			return stopErr
		}
		err = p.transport.Sync(endpoints)
	}
	if err != nil {
		return err
	}
	if !p.core.running() {
		p.transportSeed = p.transport.Addresses()
	}
	if after := len(p.transport.Owned()); after != before {
		watchLog(fmt.Sprintf("已更新 ZeroTier 直连保护：%d 个公网地址，保留现场网段路由", after))
	}
	return nil
}

func (p *winPlatform) clearTransport() {
	if err := p.cleanupTransport(); err != nil {
		watchLog("清理 ZeroTier 直连路由失败，保留记录待重试：" + err.Error())
	}
}

// The caller must stop its core first. Returning the error lets uninstall
// preserve the recovery journal instead of silently deleting user data.
func (p *winPlatform) cleanupTransport() error {
	if err := p.loadTransport(); err != nil {
		return err
	}
	if err := p.transport.Clear(); err != nil {
		return err
	}
	p.transportSeed = nil
	return nil
}
