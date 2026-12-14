package main

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/account"
	"pinming-projects/internal/boxsso"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/ztsetup"
)

// AccountView 侧栏登录条状态。
type AccountView struct {
	LoggedIn  bool       `json:"loggedIn"`
	User      panel.User `json:"user"`
	PanelBase string     `json:"panelBase"`
}

// NameCheck 网络名预检。
type NameCheck struct {
	Available bool   `json:"available"`
	Message   string `json:"message"`
}

// JoinProgress 一键加入某一步。
type JoinProgress struct {
	Step    int    `json:"step"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Done    bool   `json:"done"`
}

func (a *App) panelBase() string {
	if st, err := a.GetSettings(); err == nil {
		if b := strings.TrimRight(strings.TrimSpace(st.PanelBase), "/"); b != "" {
			return b
		}
	}
	return panel.DefaultBase
}

func (a *App) panelClient() *panel.Client {
	c := panel.New(a.panelBase())
	c.On401 = func() { _ = account.Clear() }
	return c
}

func (a *App) token() string {
	f, err := account.Load()
	if err != nil || f == nil {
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

func (a *App) expiredSavedNetwork(nwid string) bool {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if nwid == "" || a.token() == "" {
		return false
	}
	nets, err := a.panelClient().Networks(a.token())
	if err != nil {
		return false
	}
	for _, n := range nets {
		if strings.ToLower(n.NetworkID) == nwid && n.LifecycleStatus != "" && n.LifecycleStatus != "active" {
			return true
		}
	}
	return false
}

// AccountStatus 当前登录状态；有令牌时向面板刷新用户。
func (a *App) AccountStatus() AccountView {
	v := AccountView{PanelBase: a.panelBase()}
	f, err := account.Load()
	if (err != nil || f == nil || f.Token == "") && a.boxLogin() {
		f, err = account.Load()
	}
	if err != nil || f == nil || f.Token == "" {
		return v
	}
	u, err := a.panelClient().Me(f.Token)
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
	_ = a.panelClient().ReportZeroTier(t, winsys.ZeroTierAddress(), winsys.ZeroTierNetworks())
}

// Login 邮箱登录。
func (a *App) Login(email, password string) (AccountView, error) {
	s, err := a.panelClient().Login(email, password, winsys.Hostname(), "storaged")
	if err != nil {
		return AccountView{}, a.expireHint(err)
	}
	if err := a.saveSession(s); err != nil {
		return AccountView{}, err
	}
	boxsso.OptIn(account.Dir())
	return a.AccountStatus(), nil
}

// Register 桌面注册（不填 ZeroTier ID）。
func (a *App) Register(username, email, password, confirm, invite, accountType, companyName, emailCode, verificationToken string) (AccountView, error) {
	s, err := a.panelClient().Register(username, email, password, confirm, invite, winsys.Hostname(), "storaged", accountType, companyName, emailCode, verificationToken)
	if err != nil {
		return AccountView{}, a.expireHint(err)
	}
	if err := a.saveSession(s); err != nil {
		return AccountView{}, err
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

// Logout 退出并吊销令牌。
func (a *App) Logout() (AccountView, error) {
	if t := a.token(); t != "" {
		_ = a.panelClient().Logout(t)
	}
	_ = account.Clear()
	boxsso.OptOut(account.Dir())
	return a.AccountStatus(), nil
}

// ListProducts 可见商品。
func (a *App) ListProducts() ([]panel.Product, error) {
	t := a.token()
	if t == "" {
		return nil, fmt.Errorf("请先登录")
	}
	list, err := a.panelClient().Products(t)
	if err != nil {
		return nil, a.expireHint(err)
	}
	return list, nil
}

// CheckNetworkName 预检网络名。
func (a *App) CheckNetworkName(productID int, name string) (NameCheck, error) {
	t := a.token()
	if t == "" {
		return NameCheck{}, fmt.Errorf("请先登录")
	}
	ok, msg, err := a.panelClient().CheckName(t, productID, name)
	if err != nil {
		return NameCheck{}, a.expireHint(err)
	}
	return NameCheck{Available: ok, Message: msg}, nil
}

// Purchase 余额购买。requestID 空则新建。
func (a *App) Purchase(requestID string, productID int, networkName, memberAddr string, tierID int) (*panel.PurchaseResult, error) {
	t := a.token()
	if t == "" {
		return nil, fmt.Errorf("请先登录")
	}
	if strings.TrimSpace(requestID) == "" {
		requestID = newRequestID()
	}
	r, err := a.panelClient().Purchase(t, requestID, productID, networkName, memberAddr, tierID)
	if err != nil {
		return nil, a.expireHint(err)
	}
	return r, nil
}

// NewPurchaseID 生成幂等键。
func (a *App) NewPurchaseID() string { return newRequestID() }

// ListMyNetworks 我开通的网络。
func (a *App) ListMyNetworks() ([]panel.Network, error) {
	t := a.token()
	if t == "" {
		return nil, fmt.Errorf("请先登录")
	}
	list, err := a.panelClient().Networks(t)
	if err != nil {
		return nil, a.expireHint(err)
	}
	return list, nil
}

// ZTStatus 本机 ZeroTier。服务未起则读本地。
func (a *App) ZTStatus() (map[string]any, error) {
	var out map[string]any
	if err := a.cli.get("/api/admin/zerotier/status", &out); err == nil && out != nil {
		return out, nil
	}
	nets := winsys.ZeroTierNetworks()
	if nets == nil {
		nets = []string{}
	}
	var addrs []string
	for _, ad := range winsys.ZeroTierAddrs() {
		addrs = append(addrs, ad.IP.String())
	}
	return map[string]any{
		"installed": winsys.ZeroTierInstalled(),
		"address":   winsys.ZeroTierAddress(),
		"networks":  nets,
		"addrs":     addrs,
		"category":  winsys.ZeroTierNetworkCategory(),
	}, nil
}

// EnsureZeroTier 未装则通过服务下载安装，并等到能读到 10 位地址。
func (a *App) EnsureZeroTier() (string, error) {
	if !a.cli.alive() {
		return "", fmt.Errorf("请先完成第 1 步安装并启动服务")
	}
	st, err := a.ZTStatus()
	if err != nil {
		return "", err
	}
	if installed, _ := st["installed"].(bool); !installed {
		if err := a.cli.postTimeout("/api/admin/zerotier/install", map[string]string{
			"panelBase": a.panelBase(),
		}, &st, 12*time.Minute); err != nil {
			return "", err
		}
	}
	for i := 0; i < 5; i++ {
		st, _ = a.ZTStatus()
		if s, _ := st["address"].(string); len(s) == 10 {
			return strings.ToLower(s), nil
		}
		time.Sleep(3 * time.Second)
	}
	return "", fmt.Errorf("读不到本机 ZeroTier 地址，可重启电脑后重试")
}

// OpenRecharge 打开网站充值/仪表盘。已登录时带一次性票，浏览器不必再登。
func (a *App) OpenRecharge() error {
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

func (a *App) emitJoin(p JoinProgress) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "oneClickJoin", p)
	}
}

// OneClickJoin 安装（如需要）、绑定、授权、加入并重启服务。
func (a *App) OneClickJoin(nwid string) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if !ztsetup.IsNWID(nwid) {
		return "", fmt.Errorf("网络 ID 应为 16 位十六进制")
	}
	if !a.cli.alive() {
		return "", fmt.Errorf("请先完成第 1 步安装并启动服务")
	}
	t := a.token()
	if t == "" {
		return "", fmt.Errorf("请先登录")
	}

	step := func(n int, name string, ok bool, msg string, done bool) {
		a.emitJoin(JoinProgress{Step: n, Name: name, OK: ok, Message: msg, Done: done})
	}

	step(1, "检测本机", true, "正在检测 ZeroTier…", false)
	st, err := a.ZTStatus()
	if err != nil {
		step(1, "检测本机", false, err.Error(), false)
		return "", err
	}
	installed, _ := st["installed"].(bool)
	step(1, "检测本机", true, map[bool]string{true: "已安装 ZeroTier", false: "未安装，准备下载"}[installed], false)

	if !installed {
		step(2, "安装 ZeroTier", true, "正在下载并安装…", false)
		var inst map[string]any
		if err := a.cli.postTimeout("/api/admin/zerotier/install", map[string]string{
			"panelBase": a.panelBase(),
		}, &inst, 12*time.Minute); err != nil {
			step(2, "安装 ZeroTier", false, err.Error(), false)
			return "", err
		}
		st = inst
		step(2, "安装 ZeroTier", true, "安装完成", false)
	} else {
		step(2, "安装 ZeroTier", true, "已安装，跳过", false)
	}

	step(3, "读取本机地址", true, "正在读取…", false)
	addr := ""
	for i := 0; i < 5; i++ {
		st, _ = a.ZTStatus()
		if s, _ := st["address"].(string); len(s) == 10 {
			addr = strings.ToLower(s)
			break
		}
		time.Sleep(3 * time.Second)
	}
	if len(addr) != 10 {
		msg := "读不到本机 ZeroTier 地址，可重启电脑后重试"
		step(3, "读取本机地址", false, msg, false)
		return "", fmt.Errorf("%s", msg)
	}
	step(3, "读取本机地址", true, addr, false)

	step(4, "绑定账号并授权", true, "正在写入账号并授权…", false)
	if _, _, err := a.panelClient().BindNode(t, addr, winsys.Hostname()); err != nil {
		if ae, ok := err.(*panel.APIError); !ok || ae.Code != "ZT_ADDRESS_TAKEN" {
			step(4, "绑定账号并授权", false, err.Error(), false)
			return "", a.expireHint(err)
		}
	}
	if err := a.panelClient().AuthorizeSelf(t, nwid, addr, winsys.Hostname()); err != nil {
		if ae, ok := err.(*panel.APIError); !ok || ae.Code != "NETWORK_NOT_OWNED" {
			step(4, "绑定账号并授权", false, err.Error(), false)
			return "", a.expireHint(err)
		}
		step(4, "绑定账号并授权", true, "非网主，加入后由购买记录授权", false)
	} else {
		step(4, "绑定账号并授权", true, "已授权", false)
	}

	step(5, "加入网络", true, "正在加入…", false)
	if _, err := a.JoinZeroTier(nwid); err != nil {
		step(5, "加入网络", false, err.Error(), false)
		return "", err
	}
	step(5, "加入网络", true, "已加入", false)

	step(6, "重启服务", true, "正在重启储存端服务…", false)
	if _, err := a.RestartService(); err != nil {
		step(6, "重启服务", false, err.Error(), false)
		return "", err
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		o := a.GetOverview()
		if len(o.ZeroTierAddrs) > 0 {
			step(6, "重启服务", true, "已获得地址 "+strings.Join(o.ZeroTierAddrs, "、"), true)
			return "已加入网络 " + nwid, nil
		}
		time.Sleep(2 * time.Second)
	}
	step(6, "重启服务", true, "已加入，等待分配 IP（如异常请重启电脑）", true)
	return "已加入网络 " + nwid + "，等待分配 IP", nil
}

func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// RegistrationEmailCode uses the same verified registration service as the website.
func (a *App) RegistrationEmailCode(email, verificationToken string) panel.RegistrationEmailCodeResult {
	return a.panelClient().RegistrationEmailCode(email, verificationToken)
}
