package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/boxsso"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/pminstall"
	"pinming-remote/internal/pmnet"
	"pinming-remote/internal/ztsetup"
)

// App 绑定给前端的方法集合。返回 string 的方法：空串表示成功，否则是给用户看的错误。
type App struct {
	ctx      context.Context
	mu       sync.Mutex
	token    string
	user     *apiUser
	products []pminstall.InstalledPMSoftware
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.token = loadToken()
}

// ---------------------------------------------------------------------------
// 账号
// ---------------------------------------------------------------------------

// Account 当前登录状态；令牌失效时自动退回未登录。
type Account struct {
	LoggedIn bool   `json:"loggedIn"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Balance  string `json:"balance"`
	Message  string `json:"message"`
}

func (a *App) Account() Account {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		if token = a.tryBoxLogin(); token == "" {
			return Account{}
		}
	}
	var r struct {
		User apiUser `json:"user"`
	}
	if err := call("GET", "/api/desktop/me", token, nil, &r); err != nil {
		if isCode(err, "TOKEN_INVALID") {
			a.forget()
			return Account{Message: "登录已过期，请重新登录"}
		}
		return Account{Message: err.Error()}
	}
	a.mu.Lock()
	a.user = &r.User
	a.mu.Unlock()
	return Account{LoggedIn: true, Username: r.User.Username, Email: r.User.Email, Balance: r.User.Balance}
}

func (a *App) Login(email, password string) string {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return "请输入邮箱和密码"
	}
	var r struct {
		Token string `json:"token"`
	}
	body := map[string]string{"email": email, "password": password, "device_name": deviceName(), "product": "client"}
	if err := call("POST", "/api/desktop/login", "", body, &r); err != nil {
		return err.Error()
	}
	a.mu.Lock()
	a.token = r.Token
	a.mu.Unlock()
	if err := saveToken(r.Token); err != nil {
		return "登录成功，但保存登录状态失败：" + err.Error()
	}
	boxsso.OptIn(dataDir())
	return ""
}

// tryBoxLogin 没登录时借 XT盒子的登录换一份本软件的令牌；主动退出过就不借，直到手动登录一次。
func (a *App) tryBoxLogin() string {
	if boxsso.OptedOut(dataDir()) {
		return ""
	}
	s, err := boxsso.Handoff(apiBase, "lockhelper", "XTLockHelper/"+AppVersion, deviceName())
	if err != nil || s == nil || saveToken(s.Token) != nil {
		return ""
	}
	a.mu.Lock()
	a.token = s.Token
	a.mu.Unlock()
	return s.Token
}

func (a *App) Logout() {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token != "" {
		_ = call("POST", "/api/desktop/logout", token, nil, nil)
	}
	a.forget()
	boxsso.OptOut(dataDir())
}

func (a *App) forget() {
	a.mu.Lock()
	a.token, a.user = "", nil
	a.mu.Unlock()
	_ = os.Remove(tokenPath())
}

// OpenRegister 在浏览器打开网站注册页。
func (a *App) OpenRegister() { runtime.BrowserOpenURL(a.ctx, apiBase+"/register") }

// OpenSite 在浏览器打开网站（忘记密码、充值说明等）。
func (a *App) OpenSite(path string) {
	if !strings.HasPrefix(path, "/") {
		path = "/"
	}
	runtime.BrowserOpenURL(a.ctx, apiBase+path)
}

// ---------------------------------------------------------------------------
// ZeroTier 与租用
// ---------------------------------------------------------------------------

// Lease 本机节点在品茗网络锁网络里的租用情况。
type Lease struct {
	Zt          ztsetup.Status `json:"zt"`
	Balance     string         `json:"balance"`
	Product     *lockProduct   `json:"product"`
	Active      bool           `json:"active"`
	ExpiryAt    string         `json:"expiryAt"`
	LeftText    string         `json:"leftText"`
	Bound       string         `json:"bound"`       // this / other / none
	BoundDevice string         `json:"boundDevice"` // 账号正在用的另一台电脑
	CanSwitch   bool           `json:"canSwitch"`
	SwitchDays  int            `json:"switchDays"`
	Permanent   bool           `json:"permanent"`
	Source      string         `json:"source"` // owner 网络所属用户 / member 网络管理里的成员授权 / lease 账号租期 / membership 会员
	Member      *lockMember    `json:"member"`
	Message     string         `json:"message"`
	NetworkID   string         `json:"networkId"`
	LockHost    string         `json:"lockHost"`
}

func (a *App) Lease() Lease {
	l := Lease{Zt: ztsetup.Query(lockNetwork), NetworkID: lockNetwork, LockHost: lockHost}
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		l.Message = "请先登录"
		return l
	}
	s, err := fetchLease(token, l.Zt.NodeID, false)
	if err != nil {
		l.Message = err.Error()
		return l
	}
	l.Balance, l.Product = s.Balance, s.Product
	ls := s.Lease
	l.Bound, l.BoundDevice, l.CanSwitch, l.SwitchDays = ls.Bound, ls.BoundDeviceName, ls.CanSwitch, ls.SwitchDays
	l.ExpiryAt = ls.ExpiryAt
	if ls.SecondsLeft > 0 {
		l.LeftText = leftText(ls.SecondsLeft)
	}
	l.Active = ls.Active
	l.Permanent, l.Source, l.Member = ls.Permanent, ls.Source, ls.Member
	a.rememberLease(ls)
	return l
}

// Switch 用户确认后把账号换到本机使用（扣 3 天，另一台电脑撤权）。
func (a *App) Switch() string {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		return "请先登录"
	}
	st := ztsetup.Query(lockNetwork)
	if err := switchLease(token, st.NodeID); err != nil {
		return err.Error()
	}
	a.resume()
	return ""
}

// Unbind 会员解绑一台登记的电脑；解绑的是正在用的那台会立即断开它的网络锁。
func (a *App) Unbind(deviceID int) string {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		return "请先登录"
	}
	if err := unbindLease(token, ztsetup.Query(lockNetwork).NodeID, deviceID); err != nil {
		return err.Error()
	}
	return ""
}

// OpenMembership 在浏览器打开会员页。
func (a *App) OpenMembership() { runtime.BrowserOpenURL(a.ctx, apiBase+"/membership") }

func leftText(sec int64) string {
	d := sec / 86400
	h := sec % 86400 / 3600
	if d > 0 {
		return fmt.Sprintf("%d 天 %d 小时", d, h)
	}
	if h > 0 {
		return fmt.Sprintf("%d 小时", h)
	}
	return "不足 1 小时"
}

// ZtSetup 没装 ZeroTier 就下载安装，再加入品茗网络锁网络（一次 UAC）。
func (a *App) ZtSetup() string {
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "zt:progress", map[string]int64{"done": done, "total": total})
	}
	before := ztsetup.Query("")
	_, err := ztsetup.InstallAndJoin(apiBase, lockNetwork, progress)
	// 原来没装、现在装上了，才算本助手装的（一键恢复时才卸载）
	if !before.Installed && ztsetup.Query("").Installed {
		a.editState(func(s *installState) { s.ZeroTier = true })
	}
	if err != nil {
		return err.Error()
	}
	a.resume()
	return ""
}

// ZtFixCategory 把 ZeroTier 网卡从「公用」改成「专用」，否则局域网访问常被防火墙拦。
func (a *App) ZtFixCategory() string {
	if _, err := ztsetup.FixCategory(); err != nil {
		return err.Error()
	}
	return ""
}

// Buy 用余额为本机节点购买或续费一个周期。没加网的先加网，购买后服务器即时授权。
func (a *App) Buy() string {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		return "请先登录"
	}
	st := ztsetup.Query(lockNetwork)
	if !st.Installed || !st.Joined {
		if msg := a.ZtSetup(); msg != "" {
			return msg
		}
		st = ztsetup.Query(lockNetwork)
	}
	if len(st.NodeID) != 10 {
		return "读不到本机 ZeroTier 地址，请稍后重试"
	}
	body, err := deviceBody(st.NodeID)
	if err != nil {
		return err.Error()
	}
	body["member_address"] = st.NodeID
	body["client_request_id"] = requestID()
	var r struct {
		Authorized bool   `json:"authorized"`
		ExpiryAt   string `json:"expiry_at"`
	}
	if err := call("POST", "/api/desktop/lock/purchase", token, body, &r); err != nil {
		return err.Error()
	}
	a.resume()
	return ""
}

// Activate 用品茗激活码为本机开通网络锁授权。没加网的先加网；
// 刚加网时控制器可能还看不到本机，自动重试几次。
func (a *App) Activate(code string) string {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		return "请先登录"
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return "请输入激活码"
	}
	st := ztsetup.Query(lockNetwork)
	if !st.Installed || !st.Joined {
		if msg := a.ZtSetup(); msg != "" {
			return msg
		}
		st = ztsetup.Query(lockNetwork)
	}
	if len(st.NodeID) != 10 {
		return "读不到本机 ZeroTier 地址，请稍后重试"
	}
	body, err := deviceBody(st.NodeID)
	if err != nil {
		return err.Error()
	}
	body["code"] = code
	if err := call("POST", "/api/desktop/lock/activate", token, body, nil); err != nil {
		return err.Error()
	}
	a.resume()
	return ""
}

// Redeem 兑换充值码，成功返回空串。
func (a *App) Redeem(code string) string {
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	if token == "" {
		return "请先登录"
	}
	if err := call("POST", "/api/desktop/recharge-code", token, map[string]string{"code": strings.TrimSpace(code)}, nil); err != nil {
		return err.Error()
	}
	return ""
}

// ---------------------------------------------------------------------------
// 品茗盒子：PmNet 的 jencli.ini 指向锁主机
// ---------------------------------------------------------------------------

func expected() pmnet.Expected { return pmnet.Expected{Host: lockHost, Port: lockPort} }

func (a *App) BoxStatus() pmnet.Report {
	return pmnet.Inspect("", expected(), 3*time.Second)
}

// BoxRepair 备份后只改锁主机相关键；PmNet 在运行时会被拒绝，需要先退出盒子。
func (a *App) BoxRepair() string {
	_, err := pmnet.Repair("", expected())
	if err != nil && isDenied(err) && !elevate.IsElevated() {
		res, e2 := elevate.Run(pmnet.TaskRepair, []string{"", lockHost, strconv.Itoa(lockPort)}, 2*time.Minute)
		if e2 != nil {
			return e2.Error()
		}
		if !res.Ok {
			return res.Message
		}
		return ""
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// OpenBox 启动品茗盒子+。
func (a *App) OpenBox() string {
	exe := pminstall.FindBox("")
	if exe == "" {
		return "没找到品茗盒子+，请先安装"
	}
	return startExe(exe)
}

func isDenied(err error) bool {
	if os.IsPermission(err) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "access is denied") || strings.Contains(s, "denied")
}

func startExe(exe string) string {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return "启动失败：" + err.Error()
	}
	return ""
}
