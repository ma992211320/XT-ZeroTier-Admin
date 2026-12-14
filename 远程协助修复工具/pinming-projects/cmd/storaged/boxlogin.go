package main

import (
	"encoding/json"

	"pinming-projects/internal/account"
	"pinming-projects/internal/boxsso"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/winsys"
)

// boxLogin 本机没登录时借 XT盒子的登录换一份令牌（见 internal/boxsso）。
// 只在连本站时借：改成别的面板地址就不把盒子令牌发出去。主动退出过就不借，直到手动登录一次。
func (a *App) boxLogin() bool {
	if a.panelBase() != panel.DefaultBase || boxsso.OptedOut(account.Dir()) {
		return false
	}
	s, err := boxsso.Handoff(panel.DefaultBase, "storaged", "PinmingProjectsStorage/"+AppVersion, winsys.Hostname())
	if err != nil || s == nil {
		return false
	}
	ps := &panel.Session{Token: s.Token, ExpiresAt: s.ExpiresAt}
	_ = json.Unmarshal(s.User, &ps.User)
	return a.saveSession(ps) == nil
}
