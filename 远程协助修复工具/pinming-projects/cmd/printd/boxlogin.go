package main

import (
	"encoding/json"

	"pinming-projects/internal/boxsso"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/winsys"
)

// paidBoxLogin 只由设置界面在未登录时调用，后台服务沿用保存的独立令牌。
// 用户主动退出后不再借盒子登录，直到手动登录成功。调用者持有 a.mu。
func (a *App) paidBoxLogin() bool {
	if !rprint.PaidEdition || boxsso.OptedOut(rprint.DataDir()) {
		return false
	}
	key := "printer-paid"
	if rprint.PaidRole == "client" {
		key = "printer-paid-client"
	}
	s, err := boxsso.Handoff(panel.DefaultBase, key, "XTPaidPrint/"+AppVersion, winsys.Hostname())
	if err != nil || s == nil {
		return false
	}
	session := &rprint.PaidSession{Token: s.Token}
	if err := json.Unmarshal(s.User, &session.User); err != nil || session.User.ID <= 0 {
		_ = panel.New("").Logout(s.Token)
		return false
	}
	if err := rprint.SavePaidSession(session); err != nil {
		_ = panel.New("").Logout(s.Token)
		return false
	}
	return true
}
