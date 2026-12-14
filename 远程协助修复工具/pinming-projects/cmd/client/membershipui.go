package main

import (
	"fmt"
	"net/url"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/panel"
)

// OpenMembership 打开网站会员页（开通、续费、升级）。已登录时带一次性票，浏览器不必再登。
func (a *App) OpenMembership() error {
	if a.ctx == nil {
		return fmt.Errorf("窗口未就绪")
	}
	const path = "/user/membership"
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
