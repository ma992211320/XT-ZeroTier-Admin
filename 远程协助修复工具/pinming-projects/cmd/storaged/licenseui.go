package main

import (
	"fmt"
	"net/url"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/license"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/winsys"
)

func ticketFromPanel(t panel.StoragedTicket) license.Ticket {
	return license.Ticket{
		InstallID:  t.InstallID,
		UserID:     t.UserID,
		Exp:        t.Exp,
		ServerTime: t.ServerTime,
		DailyCode:  t.DailyCode,
		Signature:  t.Signature,
		PublicKey:  t.PublicKey,
	}
}

// LicenseStatus 本机许可与今日对码（由网站签发，服务自动同步）。
func (a *App) LicenseStatus() license.View {
	return license.StatusView(a.bs.Root)
}

// ActivateLicense 向网站绑定本机并收下 24 小时票。
func (a *App) ActivateLicense() (license.View, error) {
	tok := a.token()
	if tok == "" {
		return license.View{Message: "请先登录本站"}, fmt.Errorf("请先登录本站")
	}
	id, err := license.EnsureInstallID(a.bs.Root)
	if err != nil {
		return license.View{Message: err.Error()}, err
	}
	act, err := a.panelClient().ActivateStoraged(tok, id, winsys.Hostname())
	if err != nil {
		return license.View{Message: err.Error()}, a.expireHint(err)
	}
	if err := license.ApplyTicket(a.bs.Root, act.RefreshToken, ticketFromPanel(act.Ticket)); err != nil {
		return license.View{Message: err.Error()}, err
	}
	return license.StatusView(a.bs.Root), nil
}

// RefreshLicense 用续票令牌向网站自动续票并对码。
func (a *App) RefreshLicense() (license.View, error) {
	if err := renewStoredLicense(a.bs.Root, a.panelBase()); err != nil {
		return license.StatusView(a.bs.Root), err
	}
	return license.StatusView(a.bs.Root), nil
}

// OpenStoragedStore 打开网站储存端授权/商城页。
func (a *App) OpenStoragedStore() error {
	if a.ctx == nil {
		return fmt.Errorf("窗口未就绪")
	}
	path := "/user/storaged-license"
	if t := a.token(); t != "" {
		if info, err := a.panelClient().StoragedLicense(t); err == nil && info != nil && !info.Purchased {
			path = "/user/platform-mall"
		}
	}
	dest := a.panelBase() + path
	if t := a.token(); t != "" {
		ticket, err := a.panelClient().IssueWebTicket(t)
		if err != nil {
			if panel.IsNotFound(err) {
				runtime.BrowserOpenURL(a.ctx, dest)
				return nil
			}
			return a.expireHint(err)
		}
		if ticket != nil && ticket.Path != "" {
			dest = a.panelBase() + ticket.Path + "&next=" + url.QueryEscape(path)
		}
	}
	runtime.BrowserOpenURL(a.ctx, dest)
	return nil
}

func renewStoredLicense(projectRoot, panelBase string) error {
	f, err := license.Load(projectRoot)
	if err != nil {
		return err
	}
	id := f.InstallID
	if id == "" {
		id, err = license.EnsureInstallID(projectRoot)
		if err != nil {
			return err
		}
	}
	if f.RefreshToken == "" {
		return fmt.Errorf("没有续票令牌，请在设置界面重新激活")
	}
	tk, err := panel.New(panelBase).RenewStoragedTicket(id, f.RefreshToken)
	if err != nil {
		return err
	}
	return license.ApplyTicket(projectRoot, f.RefreshToken, ticketFromPanel(*tk))
}
