package main

import (
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/account"
	"pinming-projects/internal/boxsso"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/winsys"
)

// AccountView 顶栏登录条状态。
type AccountView struct {
	LoggedIn      bool       `json:"loggedIn"`
	User          panel.User `json:"user"`
	PanelBase     string     `json:"panelBase"`
	LocalZeroTier string     `json:"localZeroTier"`
}

func (a *App) panelBase() string {
	return panel.DefaultBase
}

func (a *App) panelClient() *panel.Client {
	c := panel.New(a.panelBase())
	token := a.token()
	c.On401 = func() {
		if token != "" && a.token() == token {
			_ = account.Clear()
		}
	}
	return c
}

func (a *App) token() string {
	f, err := account.Load()
	if err != nil || f == nil || !a.acceptsAccount(f.User.ID) {
		return ""
	}
	return f.Token
}

func (a *App) saveSession(s *panel.Session) error {
	return account.Save(&account.File{
		PanelBase: a.panelBase(),
		Token:     s.Token,
		ExpiresAt: s.ExpiresAt,
		User:      s.User,
	})
}

func (a *App) expireHint(err error) error {
	if panel.IsNotFound(err) {
		return fmt.Errorf("服务端暂不支持，请稍后")
	}
	if panel.IsTokenInvalid(err) {
		_ = account.Clear()
	}
	return err
}

func (a *App) localZeroTier() string {
	id := strings.ToLower(strings.TrimSpace(winsys.ZeroTierAddress()))
	if a.cli != nil {
		a.cli.SetZeroTierNodeID(id)
	}
	return id
}

// bindLocalNode 登录/注册后把本机 ZeroTier 追加到账号；已绑或本机没有节点则跳过。
func (a *App) bindLocalNode() {
	t := a.token()
	addr := a.localZeroTier()
	if t == "" || addr == "" {
		return
	}
	_, _, _ = a.panelClient().BindNode(t, addr, winsys.Hostname())
}

func (a *App) accountID() int {
	f, err := account.Load()
	if err != nil || f == nil || !a.acceptsAccount(f.User.ID) {
		return 0
	}
	return f.User.ID
}

func (a *App) acceptsAccount(id int) bool {
	return a.tabManager == nil || (a.tabAccount == id && a.workerContext().Err() == nil)
}

// pushAccountProfile 把本站姓名和账号报到已连接的储存端。
func (a *App) pushAccountProfile() {
	f, err := account.Load()
	if err != nil || f == nil || !a.acceptsAccount(f.User.ID) {
		return
	}
	name := strings.TrimSpace(f.User.Username)
	if a.cli == nil || !a.cli.Configured() {
		return
	}
	if f.User.ID > 0 {
		_ = a.cli.SetProfile(name, f.User.ID)
	} else if name != "" {
		_ = a.cli.SetAccountName(name)
	}
	a.mu.Lock()
	installID := a.installID
	a.mu.Unlock()
	if t := a.identityFor(installID); t != nil {
		if me, err := a.cli.SubmitIdentity(*t); err == nil {
			a.setMe(me)
		}
	}
}

func (a *App) afterLogin() AccountView {
	if a.tabs != nil {
		a.tabs.changeAccount(a.accountID())
	}
	a.bindLocalNode()
	v := a.AccountStatus()
	if a.tabs == nil {
		a.pushAccountProfile()
	}
	a.wakeScanSync()
	return v
}

// AccountStatus 当前本站登录状态。
func (a *App) AccountStatus() (v AccountView) {
	defer func() {
		if a.tabs != nil {
			a.tabs.changeAccount(a.accountID())
		}
	}()
	v = AccountView{PanelBase: a.panelBase(), LocalZeroTier: a.localZeroTier()}
	f, err := account.Load()
	if (err != nil || f == nil || f.Token == "") && a.boxLogin() {
		a.bindLocalNode()
		f, err = account.Load()
	}
	if err != nil || f == nil || f.Token == "" {
		return v
	}
	u, err := a.panelClient().Me(f.Token)
	current, _ := account.Load()
	if current != nil && current.Token != f.Token {
		v.LoggedIn, v.User = current.Token != "", current.User
		return v
	}
	if current == nil {
		return v
	}
	if err != nil {
		if panel.IsTokenInvalid(err) {
			_ = account.Clear()
			return v
		}
		v.LoggedIn = true
		v.User = f.User
		return v
	}
	f.User = *u
	_ = account.Save(f)
	v.LoggedIn = true
	v.User = *u
	a.reportSessionZeroTier()
	return v
}

func (a *App) reportSessionZeroTier() {
	t := a.token()
	if t == "" {
		return
	}
	_ = a.panelClient().ReportZeroTier(t, a.localZeroTier(), winsys.ZeroTierNetworks())
}

// AccountLogin 邮箱登录本站，登录后自动绑定本机 ZeroTier。
func (a *App) AccountLogin(email, password string) (AccountView, error) {
	s, err := a.panelClient().Login(email, password, winsys.Hostname(), "client")
	if err != nil {
		return AccountView{}, a.expireHint(err)
	}
	if err := a.saveSession(s); err != nil {
		return AccountView{}, err
	}
	boxsso.OptIn(account.Dir())
	return a.afterLogin(), nil
}

// AccountRegister 注册本站账号（填写姓名，不填 ZeroTier ID）。
func (a *App) AccountRegister(username, email, password, confirm, invite, accountType, companyName, emailCode, verificationToken string) (AccountView, error) {
	s, err := a.panelClient().Register(username, email, password, confirm, invite, winsys.Hostname(), "client", accountType, companyName, emailCode, verificationToken)
	if err != nil {
		return AccountView{}, a.expireHint(err)
	}
	if err := a.saveSession(s); err != nil {
		return AccountView{}, err
	}
	return a.afterLogin(), nil
}

// AccountBindLocal 手动把本机 ZeroTier 绑到当前账号。
func (a *App) AccountBindLocal() (AccountView, error) {
	t := a.token()
	if t == "" {
		return AccountView{}, fmt.Errorf("请先登录")
	}
	addr := a.localZeroTier()
	if addr == "" {
		return AccountView{}, fmt.Errorf("本机未检测到 ZeroTier，请先安装并启动")
	}
	if _, _, err := a.panelClient().BindNode(t, addr, winsys.Hostname()); err != nil {
		return AccountView{}, a.expireHint(err)
	}
	v := a.AccountStatus()
	a.pushAccountProfile()
	return v, nil
}

// AccountUnbindNode 解绑本账号下的一枚 ZeroTier。解绑本机后不会自动再绑，需重新登录或点「绑定本机」。
func (a *App) AccountUnbindNode(address string) (AccountView, error) {
	t := a.token()
	if t == "" {
		return AccountView{}, fmt.Errorf("请先登录")
	}
	if err := a.panelClient().UnbindNode(t, strings.ToLower(strings.TrimSpace(address))); err != nil {
		return AccountView{}, a.expireHint(err)
	}
	return a.AccountStatus(), nil
}

// SavedLoginView 登录框回填。
type SavedLoginView struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

// SavedLogin 本机记住的邮箱密码。
func (a *App) SavedLogin() SavedLoginView {
	s, err := account.LoadSaved()
	if err != nil || s.Email == "" || s.Password == "" {
		return SavedLoginView{}
	}
	return SavedLoginView{Email: s.Email, Password: s.Password, Remember: true}
}

// RememberLogin 勾选记住密码后写入本机。
func (a *App) RememberLogin(email, password string) error {
	return account.SaveSaved(email, password)
}

// ForgetLogin 取消勾选后删除本机已存密码。
func (a *App) ForgetLogin() error {
	return account.ClearSaved()
}

// AccountLogout 退出并吊销令牌。
func (a *App) AccountLogout() (AccountView, error) {
	a.cancelScanSync()
	if a.tabs != nil {
		a.tabs.clearRemoteIdentities()
	}
	if t := a.token(); t != "" {
		_ = a.panelClient().Logout(t)
	}
	_ = account.Clear()
	a.cancelScanSync()
	boxsso.OptOut(account.Dir())
	a.forgetIdentity()
	a.cli.SetIdentity(nil)
	if a.tabs == nil && a.cli.Configured() {
		_ = a.cli.ClearIdentity()
	}
	a.ClearPlaces()
	a.UnlockDriveAll()
	if a.drive != nil {
		a.drive.ResetState()
	}
	return a.AccountStatus(), nil
}

// OpenSiteAccount 打开网站个人中心。已登录时带一次性票，浏览器不必再登。
func (a *App) OpenSiteAccount() error {
	if a.ctx == nil {
		return fmt.Errorf("窗口未就绪")
	}
	dest := a.panelBase() + "/user/dashboard"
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
			dest = a.panelBase() + ticket.Path
		}
	}
	runtime.BrowserOpenURL(a.ctx, dest)
	return nil
}

// RegistrationEmailCode uses the same verified registration service as the website.
func (a *App) RegistrationEmailCode(email, verificationToken string) panel.RegistrationEmailCodeResult {
	return a.panelClient().RegistrationEmailCode(email, verificationToken)
}
