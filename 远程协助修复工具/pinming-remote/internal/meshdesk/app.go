package meshdesk

import (
	"context"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/boxsso"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/meshbrowsercheck"
	"pinming-remote/internal/meshroute"
	"pinming-remote/internal/meshrule"
	"pinming-remote/internal/update"
	"pinming-remote/internal/winsys"
	"pinming-remote/internal/ztsetup"
)

// App 绑定给前端的方法集合。返回 string 的方法：空串表示成功，否则是给用户看的错误。
type App struct {
	ctx          context.Context
	mu           sync.Mutex
	token        string
	lastSpeed    *speedSample // 上一次读到的出口网卡计数，算实时速度用
	tray         *trayIcon
	quitting     bool
	browserCheck *meshbrowsercheck.Session
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
	a.token = loadToken()
	tray := newTrayIcon(a.showWindow, a.quitWindow)
	a.mu.Lock()
	a.tray = tray
	a.mu.Unlock()
	// 后台没在跑（刚装完还没重新登录 Windows）就拉起来
	kickWatch()
}

// Closing the foreground window keeps it reachable from the notification area.
func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	quitting := a.quitting
	tray := a.tray
	a.mu.Unlock()
	if quitting {
		return false
	}
	if tray == nil || !tray.available() {
		choice, _ := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
			Type: runtime.ErrorDialog, Title: "无法缩小到托盘",
			Message:       "右下角托盘图标暂时不可用。可以保持窗口打开后稍后重试，或退出界面（后台组网继续运行）。",
			Buttons:       []string{"保持窗口打开", "退出界面"},
			DefaultButton: "保持窗口打开", CancelButton: "保持窗口打开",
		})
		if choice == "退出界面" {
			return false
		}
		return true
	}
	runtime.WindowHide(ctx)
	return true
}

func (a *App) showWindow() {
	a.mu.Lock()
	ctx, quitting := a.ctx, a.quitting
	a.mu.Unlock()
	if ctx != nil && !quitting {
		runtime.WindowShow(ctx)
		runtime.WindowUnminimise(ctx)
	}
}

// The tray's explicit exit and the updater must bypass close-to-tray.
// The independently installed --watch task continues managing network routes.
func (a *App) quitWindow() {
	a.mu.Lock()
	a.quitting = true
	ctx := a.ctx
	a.mu.Unlock()
	if ctx != nil {
		runtime.Quit(ctx)
	}
}

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	a.quitting = true
	tray := a.tray
	browserCheck := a.browserCheck
	a.mu.Unlock()
	if tray != nil {
		tray.close()
	}
	if browserCheck != nil {
		browserCheck.Close()
	}
}

func (a *App) getToken() string {
	if HostProduct == "xtbox" {
		return boxsso.BoxToken()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.token
}

// ---------------------------------------------------------------------------
// 账号
// ---------------------------------------------------------------------------

type Account struct {
	LoggedIn      bool   `json:"loggedIn"`
	Username      string `json:"username"`
	Email         string `json:"email"`
	Message       string `json:"message"`
	NeedsBoxLogin bool   `json:"needsBoxLogin"`
}

func (a *App) Account() Account {
	token := a.getToken()
	if token == "" {
		if HostProduct == "xtbox" {
			return Account{NeedsBoxLogin: true, Message: "请在 XT盒子的个人中心登录，组网会自动使用这个账号。"}
		}
		if token = a.tryBoxLogin(); token == "" {
			return Account{}
		}
	}
	var r struct {
		User apiUser `json:"user"`
	}
	if err := call("GET", "/api/desktop/me", token, nil, &r); err != nil {
		if isCode(err, "TOKEN_INVALID") {
			if HostProduct == "xtbox" {
				return Account{NeedsBoxLogin: true, Message: "XT盒子登录已过期，请在个人中心重新登录。"}
			}
			a.forget()
			return Account{Message: "登录已过期，请重新登录"}
		}
		return Account{Message: err.Error()}
	}
	return Account{LoggedIn: true, Username: r.User.Username, Email: r.User.Email}
}

func (a *App) Login(email, password string) string {
	if HostProduct == "xtbox" {
		return "请在 XT盒子的个人中心登录。"
	}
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
	kickWatch()
	return ""
}

// tryBoxLogin 没登录时借 XT盒子的登录换一份本软件的令牌；主动退出过就不借，直到手动登录一次。
func (a *App) tryBoxLogin() string {
	if boxsso.OptedOut(dataDir()) {
		return ""
	}
	s, err := boxsso.Handoff(apiBase, "meshhelper", "XTMeshHelper/"+AppVersion, deviceName())
	if err != nil || s == nil || saveToken(s.Token) != nil {
		return ""
	}
	a.mu.Lock()
	a.token = s.Token
	a.mu.Unlock()
	kickWatch()
	return s.Token
}

// Logout 退出登录后后台会撤掉出口路由，恢复直连。
func (a *App) Logout() {
	if HostProduct == "xtbox" {
		return
	}
	if token := a.getToken(); token != "" {
		_ = call("POST", "/api/desktop/logout", token, nil, nil)
	}
	a.forget()
	boxsso.OptOut(dataDir())
	kickWatch()
}

func (a *App) forget() {
	a.mu.Lock()
	a.token = ""
	a.mu.Unlock()
	_ = os.Remove(tokenPath())
}

func (a *App) OpenRegister() { runtime.BrowserOpenURL(a.ctx, apiBase+"/register") }

// ---------------------------------------------------------------------------
// 组网与出口
// ---------------------------------------------------------------------------

// Overview 窗口主界面：本机 ZeroTier、各网络可选出口、本机当前出口。
type Overview struct {
	Zt       ztsetup.Status `json:"zt"`
	Joined   []string       `json:"joined"`
	Networks []meshNetwork  `json:"networks"`
	Status   routeStatus    `json:"status"`
	Quota    *meshQuota     `json:"quota"`
	Error    string         `json:"error"`
}

func (a *App) Overview() Overview {
	o := Overview{Zt: ztsetup.Query(""), Status: loadStatus()}
	o.Joined = meshroute.ParseNetworks(winsys.RunZeroTierCli("listnetworks"))
	token := a.getToken()
	if token == "" || o.Zt.NodeID == "" {
		return o
	}
	cfg, err := fetchConfig(token, o.Zt.NodeID, o.Joined)
	if err != nil {
		o.Error = err.Error()
		return o
	}
	o.Networks = cfg.Networks
	o.Quota = cfg.Quota
	return o
}

// LiveState reads local progress without ZeroTier CLI or control-plane requests.
// Processed acknowledges a completed check, not a guarantee of successful routing.
type liveState struct {
	Status    routeStatus `json:"status"`
	Requested string      `json:"requested"`
	Processed string      `json:"processed"`
}

func (a *App) LiveState() liveState {
	requested, _ := os.ReadFile(kickPath())
	processed, _ := os.ReadFile(processedKickPath())
	return liveState{Status: loadStatus(), Requested: string(requested), Processed: string(processed)}
}

// Choose 选出口（exitID=0 表示不走出口），保存到网站后让后台立即生效。
func (a *App) Choose(networkID string, exitID int) string {
	token := a.getToken()
	node := ztsetup.Query("").NodeID
	if token == "" || node == "" {
		return "请先登录并安装 ZeroTier"
	}
	if err := chooseExit(token, node, networkID, exitID); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}

// Latency 并发 ping 各出口的 ZeroTier IP，返回毫秒；不通为 -1。普通权限即可。
func (a *App) Latency(gateways []string) map[string]int {
	out := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, gw := range gateways {
		if net.ParseIP(gw).To4() == nil {
			continue
		}
		wg.Add(1)
		go func(gw string) {
			defer wg.Done()
			ms := pingMs(gw)
			if ms < 0 { // 新路径上第一个包偶尔会丢，再测一次
				ms = pingMs(gw)
			}
			mu.Lock()
			out[gw] = ms
			mu.Unlock()
		}(gw)
	}
	wg.Wait()
	return out
}

var rxPingMs = regexp.MustCompile(`[=<]\s*(\d+)\s*ms`)

// pingMs 取 ping 输出里的往返时间（中英文系统都是「=12ms」或「<1ms」）；不通返回 -1。
// 发 2 个包取第一个回来的，丢包线路上不至于总显示「不通」。
func pingMs(ip string) int {
	out, err := winsys.RunHidden(8*time.Second, "ping", "-n", "2", "-w", "1500", ip)
	if err != nil || !strings.Contains(strings.ToUpper(out), "TTL=") {
		return -1
	}
	if m := rxPingMs.FindStringSubmatch(out); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return -1
}

// RuleSettings 当前的分流方式（全局 / 智能分流 / 指定网站）。
func (a *App) RuleSettings() meshrule.Settings { return loadRuleSettings() }

// SaveRules 保存分流方式；items 每行一个域名或 IP 段。保存后后台马上切换。
func (a *App) SaveRules(mode, items string) string {
	if mode != meshrule.ModeGlobal && mode != meshrule.ModeSmart && mode != meshrule.ModeList {
		return "请选择分流方式"
	}
	lines := strings.Split(strings.ReplaceAll(items, "\r", ""), "\n")
	domains, cidrs, bad := meshrule.ParseItems(lines)
	if len(bad) > 0 {
		return "这几行不是网址或 IP 段：" + strings.Join(bad, "、")
	}
	if mode == meshrule.ModeList && len(domains)+len(cidrs) == 0 {
		return "「指定网站」模式请至少填一个网站"
	}
	if len(domains)+len(cidrs) > 500 {
		return "最多 500 条"
	}
	st := loadRuleSettings()
	st.Mode, st.Items = mode, append(domains, cidrs...)
	if len(st.Applications) > 0 {
		st.AppPreviousMode = mode
		st.Mode = meshrule.ModeApps
	}
	if err := saveRuleSettings(st); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}

// Apply 不改选择，只让后台马上重新检查一次。
func (a *App) Apply() { kickWatch() }

// Join 安装 ZeroTier（没装时）并加入网络；需要一次管理员确认。
func (a *App) Join(nwid string) string {
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "zt:progress", map[string]int64{"done": done, "total": total})
	}
	if _, err := ztsetup.InstallAndJoin(apiBase, nwid, progress); err != nil {
		return err.Error()
	}
	kickWatch()
	return ""
}

// OpenNetwork 在浏览器打开网站的网络列表（管理员设置出口、授权成员都在那里）。
func (a *App) OpenNetwork() { runtime.BrowserOpenURL(a.ctx, apiBase+"/user/networks") }

// OpenMall 在浏览器打开平台商城的出口流量。
func (a *App) OpenMall() { runtime.BrowserOpenURL(a.ctx, apiBase+"/user/platform-mall?t=exit_traffic") }

// ---------------------------------------------------------------------------
// 自动更新：查 /api/assist/latest?app=meshhelper，下载校验后以 /SILENT 运行安装包
// ---------------------------------------------------------------------------

type UpdateInfo struct {
	Available bool    `json:"available"`
	Current   string  `json:"current"`
	Version   string  `json:"version"`
	SizeMB    float64 `json:"sizeMb"`
	Error     string  `json:"error"`
}

func (a *App) CheckUpdate() UpdateInfo {
	r := UpdateInfo{Current: AppVersion}
	if AppVersion == "dev" || HostProduct == "xtbox" {
		return r
	}
	info, err := update.CheckAppAuth(apiBase, "meshhelper", AppVersion, 8*time.Second)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if info != nil {
		r.Available, r.Version, r.SizeMB = true, info.Version, float64(info.Size)/1024/1024
	}
	return r
}

func (a *App) DoUpdate() string {
	if HostProduct == "xtbox" {
		return "组网已包含在 XT盒子里，请使用盒子左下角的检查更新"
	}
	info, err := update.CheckAppAuth(apiBase, "meshhelper", AppVersion, 8*time.Second)
	if err != nil {
		return "检查更新失败：" + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}
	// 安装包受下载门槛管：带本助手登录的令牌下载
	path, err := update.DownloadAuth(info, a.getToken(), os.TempDir(), 10*time.Minute, progress)
	if err != nil {
		return "下载失败：" + err.Error()
	}
	if err := elevate.Launch(path, []string{"/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART"}); err != nil {
		return "启动安装程序失败：" + err.Error()
	}
	a.quitWindow()
	return ""
}
