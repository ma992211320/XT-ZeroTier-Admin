package main

import (
	"fmt"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"pinming-projects/internal/boxsso"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/winsys"
	"strings"
)

type PaidAccountView struct {
	LoggedIn  bool   `json:"loggedIn"`
	Name      string `json:"name"`
	Balance   string `json:"balance"`
	Remainder string `json:"remainder"`
	Total     string `json:"total"`
	Error     string `json:"error"`
	// 服务端：能不能开收款共享（Ultra 会员或买了共享端使用权）
	Share *PaidShareAccess `json:"share,omitempty"`
}

// PaidShareAccess 平台 share_access 的结果。Source：admin / ultra / license。
type PaidShareAccess struct {
	Allowed   bool   `json:"allowed"`
	Source    string `json:"source"`
	ExpiresAt string `json:"expires_at"`
	Message   string `json:"message"`
	BuyURL    string `json:"buy_url"`
	MemberURL string `json:"member_url"`
}

// paidShareAccess 查平台：服务端登录账户能否开启收款共享。
func paidShareAccess(token string) (*PaidShareAccess, error) {
	var a PaidShareAccess
	if err := panel.New("").PrintCall(token, "share_access", map[string]any{}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func (a *App) PaidAccount() PaidAccountView {
	v := PaidAccountView{}
	if !rprint.PaidEdition {
		return v
	}
	a.mu.Lock()
	s, err := rprint.LoadPaidSession()
	if err != nil && a.paidBoxLogin() {
		s, err = rprint.LoadPaidSession()
	}
	a.mu.Unlock()
	if err != nil {
		return v
	}
	c := panel.New("")
	u, err := c.Me(s.Token)
	if err != nil {
		v.Error = err.Error()
		if panel.IsTokenInvalid(err) {
			_ = rprint.SavePaidSession(nil)
		}
		return v
	}
	v.LoggedIn = true
	v.Name = u.Username
	var w struct {
		Balance   string `json:"balance"`
		Remainder string `json:"remainder"`
		Total     string `json:"total"`
	}
	if err = c.PrintCall(s.Token, "account", map[string]any{}, &w); err != nil {
		v.Error = err.Error()
		return v
	}
	v.Balance = w.Balance
	v.Remainder = w.Remainder
	v.Total = w.Total
	if rprint.PaidRole == "server" {
		if v.Share, err = paidShareAccess(s.Token); err != nil {
			v.Error = "查询共享端权限失败: " + err.Error()
		}
	}
	return v
}
func (a *App) PaidLogin(email, password string) PaidAccountView {
	if !rprint.PaidEdition {
		return PaidAccountView{Error: "请使用收费版"}
	}
	s, err := panel.New("").Login(strings.TrimSpace(email), password, winsys.Hostname()+" 收费打印", "client")
	if err != nil {
		return PaidAccountView{Error: err.Error()}
	}
	a.mu.Lock()
	err = rprint.SavePaidSession(&rprint.PaidSession{Token: s.Token, User: s.User})
	if err == nil {
		boxsso.OptIn(rprint.DataDir())
	}
	a.mu.Unlock()
	if err != nil {
		_ = panel.New("").Logout(s.Token)
		return PaidAccountView{Error: err.Error()}
	}
	return a.PaidAccount()
}
func (a *App) PaidLogout() string {
	if !rprint.PaidEdition {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := rprint.LoadPaidSession()
	if err == nil {
		if err = panel.New("").Logout(s.Token); err != nil && !panel.IsTokenInvalid(err) {
			return "退出失败，请联网后重试: " + err.Error()
		}
	}
	cfg, cfgErr := rprint.LoadConfig(rprint.ConfigPath())
	if cfgErr != nil {
		return cfgErr.Error()
	}
	cfg.Share.Enabled = false
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		return err.Error()
	}
	if err = rprint.SavePaidSession(nil); err != nil {
		return err.Error()
	}
	boxsso.OptOut(rprint.DataDir())
	return ""
}
func (a *App) PaidOpenAccount() {
	if rprint.PaidEdition {
		wruntime.BrowserOpenURL(a.ctx, panel.DefaultBase+"/user/print-billing")
	}
}

// PaidOpenBuy 在浏览器打开平台商城的收费打印共享端使用权；member 为 true 时打开会员页。
func (a *App) PaidOpenBuy(member bool) {
	if !rprint.PaidEdition {
		return
	}
	path := "/user/platform-mall?t=print_share"
	if member {
		path = "/membership?need=ultra&app=printer-paid"
	}
	wruntime.BrowserOpenURL(a.ctx, panel.DefaultBase+path)
}
func (a *App) PaidRecharge() {
	if rprint.PaidEdition {
		wruntime.BrowserOpenURL(a.ctx, panel.DefaultBase+"/user/recharge-code")
	}
}

// serverNoRemote 服务端只共享打印机，不添加远程打印机。
const serverNoRemote = "服务端只负责共享本机打印机；要打印的电脑请装 XT远程打印收费版用户端"

// PaidUsersView 服务端用户列表：添加过本账户收费打印机的用户，带已完成打印的汇总。
type PaidUsersView struct {
	Users []map[string]any `json:"users"`
	Error string           `json:"error"`
}

// PaidJobsView 服务端打印明细：文件名、页数、份数、金额等。
type PaidJobsView struct {
	Jobs  []map[string]any `json:"jobs"`
	Error string           `json:"error"`
}

func (a *App) PaidUsers() PaidUsersView {
	v := PaidUsersView{Users: []map[string]any{}}
	if rprint.PaidRole != "server" {
		return v
	}
	s, err := rprint.LoadPaidSession()
	if err != nil {
		v.Error = "请先登录收款账户"
		return v
	}
	if err = panel.New("").PrintCall(s.Token, "owner_users", map[string]any{}, &v.Users); err != nil {
		v.Error = err.Error()
	}
	return v
}

// PaidUserJobs userID 为 0 时列出全部用户的打印明细；page 从 1 开始，每页 200 条。
func (a *App) PaidUserJobs(userID, page int) PaidJobsView {
	v := PaidJobsView{Jobs: []map[string]any{}}
	if rprint.PaidRole != "server" {
		return v
	}
	s, err := rprint.LoadPaidSession()
	if err != nil {
		v.Error = "请先登录收款账户"
		return v
	}
	if err = panel.New("").PrintCall(s.Token, "owner_jobs", map[string]any{"user_id": userID, "page": page}, &v.Jobs); err != nil {
		v.Error = err.Error()
	}
	return v
}

func (a *App) paidAccess(p *rprint.PaidPrinter) error {
	if p == nil {
		return fmt.Errorf("请搜索并添加收费版共享的打印机")
	}
	s, err := rprint.LoadPaidSession()
	if err != nil {
		return err
	}
	var access rprint.PaidPrinter
	if err = panel.New("").PrintCall(s.Token, "access", map[string]any{"printer_id": p.ID}, &access); err != nil {
		return err
	}
	if access.OwnerID != p.OwnerID || access.UnitPrice != p.UnitPrice {
		return fmt.Errorf("打印机的收款账户或单价已变更，请重新搜索后添加")
	}
	return nil
}
func (a *App) SavePaidShare(enabled bool, printers []string, key string, prices map[string]string) string {
	if !rprint.PaidEdition {
		return "请使用收费版"
	}
	if rprint.PaidRole == "client" {
		return "用户端不能共享打印机，接打印机的电脑请装 XT远程打印收费版服务端"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return err.Error()
	}
	s, err := rprint.LoadPaidSession()
	if err != nil {
		return err.Error()
	}
	if enabled && rprint.NewPDFPrinter() == nil {
		return "缺少打印渲染组件，请解压收费版完整安装包后运行"
	}
	if enabled {
		// 开共享前先问平台：没买共享端使用权、也不是 Ultra 会员的不能开
		acc, err := paidShareAccess(s.Token)
		if err != nil {
			return "查询共享端权限失败: " + err.Error()
		}
		if !acc.Allowed {
			return acc.Message
		}
	}
	install, err := rprint.PaidInstallID()
	if err != nil {
		return err.Error()
	}
	names := map[string]bool{}
	for _, p := range printers {
		if names[p] {
			return "打印机重复"
		}
		names[p] = true
	}
	newPrices := map[string]rprint.PaidPrinter{}
	client := panel.New("")
	for _, p := range printers {
		var quote rprint.PaidPrinter
		err = client.PrintCall(s.Token, "register", map[string]any{"install_id": install, "printer_name": p, "unit_price": strings.TrimSpace(prices[p]), "active": enabled}, &quote)
		if err != nil {
			return p + ": " + err.Error()
		}
		newPrices[p] = quote
	}
	for p, old := range cfg.Share.Prices {
		if !names[p] && old.OwnerID == s.User.ID {
			if err = client.PrintCall(s.Token, "register", map[string]any{"install_id": install, "printer_name": p, "unit_price": old.UnitPrice, "active": false}, nil); err != nil {
				return err.Error()
			}
		}
	}
	cfg.Share.Enabled = enabled
	cfg.Share.Printers = printers
	cfg.Share.Key = strings.TrimSpace(key)
	cfg.Share.Prices = newPrices
	if enabled {
		if err = winsys.EnsureFirewallRule(fwRule, cfg.Share.Port, "TCP", "LocalSubnet"); err != nil {
			return err.Error()
		}
	}
	if err = rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		return err.Error()
	}
	return a.ensureService()
}

// PaidSetSides 设置统一收费队列的单双面。计费仍按实际文档面数，不因双面减少。
func (a *App) PaidSetSides(id, sides string) string {
	if !rprint.PaidEdition {
		return "请使用收费版"
	}
	if sides != "" && rprint.NormalizeSides(sides) != sides {
		return "单双面设置无效"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return err.Error()
	}
	_, remote := cfg.FindRemote(id)
	if remote == nil || remote.Paid == nil {
		return "收费打印机不存在"
	}
	if sides != "" && sides != "one-sided" && !remote.Paid.Duplex {
		return "这台打印机不支持自动双面"
	}
	remote.PaidSides = sides
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		return err.Error()
	}
	return ""
}
