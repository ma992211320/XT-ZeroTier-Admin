package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/account"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/proto"
)

func (a *App) isTabAccountProven() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tabAccountProven
}

func (a *App) resetTabAccountProof() {
	a.mu.Lock()
	a.tabAccountProven = false
	a.mu.Unlock()
}

// The storage remembers a verified website identity for a device credential.
// Verify the identity separately from device approval before exposing a fresh tab.
func (a *App) verifyTabAccount() error {
	if a.tabManager == nil || a.isTabAccountProven() {
		return nil
	}
	me, err := a.cli.Me()
	if err != nil {
		return fmt.Errorf("暂时无法确认储存端的账号身份：%w", err)
	}
	if me.AccountID != a.tabAccount {
		if a.tabAccount != 0 {
			return fmt.Errorf("储存端尚未确认当前账号身份，请稍后刷新")
		}
		ctx, cancel := context.WithTimeout(a.workerContext(), stateProbeTimeout)
		defer cancel()
		if err := a.cli.ClearIdentityCtx(ctx); err != nil {
			return fmt.Errorf("无法清理该设备在储存端的旧账号身份：%w", err)
		}
		me = proto.Me{Role: proto.RoleUnverified}
	}
	a.setMe(me)
	a.mu.Lock()
	a.tabAccountProven = true
	a.mu.Unlock()
	return nil
}

// 身份票 24 小时有效，用满 6 小时就换；网站暂时不可用时 10 分钟后再试。
const (
	identityRenewAfter = 6 * time.Hour
	identityRetryAfter = 10 * time.Minute
)

type identityCache struct {
	mu        sync.Mutex
	installID string
	accountID int
	ticket    *proto.IdentityTicket
	gotAt     time.Time
	failAt    time.Time
	me        proto.Me
}

// identityFor 当前登录账号在这台储存端上的身份票。未登录或储存端未激活时返回 nil。
func (a *App) identityFor(installID string) *proto.IdentityTicket {
	installID = strings.TrimSpace(installID)
	f, err := account.Load()
	if installID == "" || err != nil || f == nil || f.Token == "" || f.User.ID <= 0 || !a.acceptsAccount(f.User.ID) {
		a.idc.mu.Lock()
		a.idc.ticket = nil
		a.idc.mu.Unlock()
		return nil
	}
	c := &a.idc
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.installID != installID || c.accountID != f.User.ID {
		c.ticket, c.me, c.gotAt, c.failAt = nil, proto.Me{}, time.Time{}, time.Time{}
	}
	if c.installID == installID && c.accountID == f.User.ID {
		if c.ticket != nil && time.Since(c.gotAt) < identityRenewAfter {
			return c.ticket
		}
		if time.Since(c.failAt) < identityRetryAfter {
			return c.ticket
		}
	}
	t, err := a.panelClient().IssueIdentity(f.Token, installID)
	if err != nil {
		c.installID, c.accountID, c.failAt = installID, f.User.ID, time.Now()
		if panel.IsTokenInvalid(err) {
			c.ticket = nil
		}
		return c.ticket
	}
	c.installID, c.accountID = installID, f.User.ID
	c.ticket = &proto.IdentityTicket{
		InstallID: t.InstallID, AccountID: t.AccountID, Name: t.Name,
		Exp: t.Exp, ServerTime: t.ServerTime, Signature: t.Signature,
	}
	c.gotAt = time.Now()
	c.failAt = time.Time{}
	return c.ticket
}

// forgetIdentity 退出登录时丢掉缓存的身份票。
func (a *App) forgetIdentity() {
	a.idc.mu.Lock()
	a.idc.ticket = nil
	a.idc.installID = ""
	a.idc.accountID = 0
	a.idc.me = proto.Me{}
	a.idc.mu.Unlock()
}

func (a *App) setMe(me proto.Me) {
	a.idc.mu.Lock()
	a.idc.me = me
	a.idc.mu.Unlock()
}

// refreshMe 向储存端问一次当前身份。旧储存端没有接口时按未验证处理。
func (a *App) refreshMe() proto.Me {
	if a.cli == nil || !a.cli.Configured() {
		return proto.Me{Role: proto.RoleUnverified}
	}
	me, err := a.cli.Me()
	if err != nil {
		me = proto.Me{Role: proto.RoleUnverified}
	}
	a.setMe(me)
	return me
}

// RefreshMe 重新向储存端核对身份，界面打开设置或定时刷新时调。
func (a *App) RefreshMe() proto.Me { return a.refreshMe() }

// Me 当前设备在储存端上的身份：管理员、副管理员、成员或未验证。
func (a *App) Me() proto.Me {
	a.idc.mu.Lock()
	me := a.idc.me
	a.idc.mu.Unlock()
	if me.Role == "" {
		return a.refreshMe()
	}
	return me
}
