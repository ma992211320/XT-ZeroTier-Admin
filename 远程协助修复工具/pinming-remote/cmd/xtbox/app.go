//go:build windows

package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/boxsso"
	"pinming-remote/internal/meshdesk"
)

// App 绑定给前端的方法。返回 string 的方法：空串表示成功，否则是给用户看的错误。
type App struct {
	remoteMu            sync.Mutex
	pendingStops        map[string]stopApproval
	networkRemovalUntil time.Time
	ctx                 context.Context
	mu                  sync.Mutex
	token               string
	catalog             map[string]catalogApp
	busy                map[string]string // 正在进行的操作：download / queued / install / uninstall
	opMu                sync.Mutex        // 同一时间只跑一个安装/卸载（安装程序互相会冲突）；下载不占它
}

func NewApp() *App { return &App{catalog: map[string]catalogApp{}, busy: map[string]string{}} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.token = boxsso.BoxToken()
}

// bringToFront 用户又打开了一次盒子：还原并显示已开的窗口。
// 别的进程触发的前台切换可能被 Windows 拦下，临时置顶一下保证窗口露出来。
func (a *App) bringToFront() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	runtime.WindowSetAlwaysOnTop(a.ctx, true)
	runtime.WindowSetAlwaysOnTop(a.ctx, false)
}

func (a *App) getToken() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.token
}

// ---------------------------------------------------------------------------
// 账号
// ---------------------------------------------------------------------------

func (a *App) Login(email, password string) string {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return "请输入邮箱和密码"
	}
	var r struct {
		Token string `json:"token"`
	}
	host, _ := os.Hostname()
	body := map[string]string{"email": email, "password": password, "device_name": strings.TrimSpace("XT盒子 " + host), "product": "client"}
	if err := call("POST", "/api/desktop/login", "", body, &r); err != nil {
		return err.Error()
	}
	a.mu.Lock()
	err := boxsso.SaveBoxToken(r.Token)
	if err != nil {
		a.mu.Unlock()
		return "登录成功，但保存登录状态失败：" + err.Error()
	}
	a.token = r.Token
	a.mu.Unlock()
	go meshdesk.StartBoxWatch()
	return ""
}

// Logout 退出盒子及内置组网。通过 SSO 登录的独立软件使用各自的令牌。
func (a *App) Logout() {
	t := a.getToken()
	a.forget(t)
	if t != "" {
		_ = call("POST", "/api/desktop/logout", t, nil, nil)
	}
}

func (a *App) forget(token string) {
	a.mu.Lock()
	if token == "" || a.token != token {
		a.mu.Unlock()
		return
	}
	boxsso.ClearBoxToken()
	a.token = ""
	a.mu.Unlock()
	go meshdesk.StartBoxWatch()
}

// Profile 个人中心：账号、余额、名下服务到期情况（/api/box/profile）。未登录返回 nil。
func (a *App) Profile() map[string]any {
	t := a.getToken()
	if t == "" {
		return nil
	}
	var r map[string]any
	if err := call("GET", "/api/box/profile", t, nil, &r); err != nil {
		if isCode(err, "TOKEN_INVALID") {
			a.forget(t)
			return nil
		}
		return map[string]any{"error": err.Error()}
	}
	return r
}

// BuyMembership 用余额开通 / 续费 / 升级会员（tier: pro / ultra，period: month / year）。成功返回空串。
func (a *App) BuyMembership(tier, period string) string {
	t := a.getToken()
	if t == "" {
		return "请先登录"
	}
	var r map[string]any
	if err := call("POST", "/api/box/membership/buy", t, map[string]string{"tier": tier, "period": period}, &r); err != nil {
		if isCode(err, "TOKEN_INVALID") {
			a.forget(t)
		}
		return err.Error()
	}
	return ""
}

// OpenWeb 在浏览器打开网站。已登录时带一次性票直接登录，next 只能是网站允许的几个页面（如 /user/platform-mall）。
func (a *App) OpenWeb(next string) {
	target := apiBase + "/login"
	if next == "register" {
		target = apiBase + "/register"
	} else {
		next = websiteDestination(next)
		if next != "" {
			target = apiBase + next
		}
		if t := a.getToken(); t != "" {
			var r struct {
				Path string `json:"path"`
			}
			if err := call("POST", "/api/desktop/web-ticket", t, nil, &r); err == nil && strings.HasPrefix(r.Path, "/sso/web?ticket=") {
				target = apiBase + r.Path
				if next != "" {
					target += "&next=" + url.QueryEscape(next)
				}
			}
		}
	}
	runtime.BrowserOpenURL(a.ctx, target)
}

// ---------------------------------------------------------------------------
// 软件清单
// ---------------------------------------------------------------------------

type Overview struct {
	LoggedIn bool      `json:"loggedIn"`
	Username string    `json:"username"`
	Email    string    `json:"email"`
	Offline  bool      `json:"offline"`
	Message  string    `json:"message"`
	Apps     []AppView `json:"apps"`
}

// Overview 拉清单 + 查本机安装情况。令牌失效自动退回未登录再拉一次。
func (a *App) Overview() Overview {
	token := a.getToken()
	c, offline, err := fetchCatalog(token)
	var o Overview
	if err != nil && isCode(err, "TOKEN_INVALID") {
		a.forget(token)
		o.Message = "登录已过期，请重新登录"
		token = ""
		c, offline, err = fetchCatalog("")
	}
	if err != nil {
		o.Message = err.Error()
		o.Offline = true
		o.LoggedIn = token != ""
		return o
	}
	o.Offline = offline
	if offline {
		o.Message = "连不上服务器，只显示上次的清单：可以打开、卸载，暂时不能安装和更新"
	}
	o.LoggedIn = token != "" && (c.LoggedIn || offline)
	if c.User != nil {
		o.Username, o.Email = c.User.Username, c.User.Email
	}
	st := loadSettings()
	m := map[string]catalogApp{}
	a.mu.Lock()
	busy := map[string]string{}
	for k, v := range a.busy {
		busy[k] = v
	}
	a.mu.Unlock()
	for _, app := range append(c.Apps, c.ManagedApps...) {
		if app.Blocked != "" && !app.ManagementOnly {
			continue
		}
		v := a.view(app, st, busy[app.Key])
		if app.ManagementOnly && !v.Installed {
			continue
		}
		v.ManagementOnly = app.ManagementOnly
		if app.ManagementOnly {
			v.Action = "manage"
			v.CanOpen = false
			v.History = nil
			v.Dup = nil
			v.Portable = nil
		}
		m[app.Key] = app
		o.Apps = append(o.Apps, v)
	}
	a.mu.Lock()
	a.catalog = m
	a.mu.Unlock()
	return o
}

func (a *App) view(app catalogApp, st settings, busy string) AppView {
	stable := findInstalled(app.RegKey, app.RegName)
	beta := installed{}
	if app.separateBeta() {
		beta = findInstalled(app.BetaRegKey, "")
	}
	ch := pickChannel(app, st.Channels[app.Key], stable, beta)
	inst := stable
	if ch == "beta" && app.separateBeta() {
		inst = beta
	}
	if app.ManagementOnly && !inst.Found {
		if stable.Found {
			inst = stable
			ch = "stable"
		} else if beta.Found {
			inst = beta
			ch = "beta"
		}
	}
	v := buildView(app, ch, inst)
	v.Busy = busy
	if d := findDup(app, stable, beta); d != nil {
		d.Kept = st.DupKept[app.Key] == d.Sig
		v.Dup = d
	}
	if inst.Found {
		v.Portable = portableView(app, ch, st)
	}
	return v
}

// SetChannel 切换某个软件看正式版还是测试版（只记住选择，不自动安装）。
func (a *App) SetChannel(key, channel string) {
	if channel != "stable" && channel != "beta" {
		return
	}
	_ = changeSettings(func(st *settings) { st.Channels[key] = channel })
}

func (a *App) InstallLocations() (installLocations, error) {
	exe, err := os.Executable()
	if err != nil {
		return installLocations{}, err
	}
	return loadSettings().locations(filepath.Dir(exe)), nil
}

func (a *App) BrowseInstallLocation(current string) (string, error) {
	opts := runtime.OpenDialogOptions{Title: "选择文件夹", CanCreateDirectories: true}
	if info, err := os.Stat(current); err == nil && info.IsDir() {
		opts.DefaultDirectory = current
	}
	return runtime.OpenDirectoryDialog(a.ctx, opts)
}

func (a *App) SaveInstallLocations(downloadDir, installDir string) error {
	downloadDir, err := normalizeLocation(downloadDir)
	if err != nil {
		return err
	}
	installDir, err = normalizeLocation(installDir)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	defaults := (settings{}).locations(filepath.Dir(exe))
	if strings.EqualFold(downloadDir, defaults.DownloadDir) {
		downloadDir = ""
	}
	if strings.EqualFold(installDir, defaults.InstallDir) {
		installDir = ""
	}
	return changeSettings(func(st *settings) {
		st.DownloadDir, st.InstallDir = downloadDir, installDir
	})
}

func (a *App) app(key string) (catalogApp, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	app, ok := a.catalog[key]
	if !ok {
		return app, errors.New("清单里没有这个软件，请刷新")
	}
	return app, nil
}

func (a *App) setBusy(key, op string) {
	a.mu.Lock()
	if op == "" {
		delete(a.busy, key)
	} else {
		a.busy[key] = op
	}
	a.mu.Unlock()
}

// claim 标记这个软件开始处理；已经在处理（同一张卡片连点）返回 false。
func (a *App) claim(key, op string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy[key] != "" {
		return false
	}
	a.busy[key] = op
	return true
}

func (a *App) anyBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.busy) > 0
}

// waitTurn 排队等别的软件装完/卸完再动手：MSI 同一时间只能装一个，几个安装包也会装同一批公共组件。
// 调用方拿到后要 a.opMu.Unlock()。
func (a *App) waitTurn(key string) {
	if a.opMu.TryLock() {
		return
	}
	a.setBusy(key, "queued")
	a.emit(key, "queued", 0, 0)
	a.opMu.Lock()
}

func (a *App) emit(key, phase string, done, total int64) {
	runtime.EventsEmit(a.ctx, "box:progress", map[string]any{"key": key, "phase": phase, "done": done, "total": total})
}

// Install 安装、更新或切换渠道：下载所选渠道的安装包（校验 sha256）→ 弹一次 UAC 静默安装。
// 几个软件可以同时下载，安装那一步排队一个一个来。
func (a *App) Install(key string) string {
	app, err := a.app(key)
	if err != nil {
		return err.Error()
	}
	if app.ManagementOnly || app.Blocked != "" {
		return "当前无下载或使用权限，仅可管理已安装的软件"
	}
	if !a.claim(key, "download") {
		return app.Name + "正在处理，请稍等"
	}
	defer a.setBusy(key, "")
	v := a.view(app, loadSettings(), "")
	switch v.Action {
	case "login":
		return "请先登录再安装"
	case "buy":
		if app.BlockText != "" {
			return app.BlockText
		}
		return "请先购买使用权再安装"
	}
	p := app.pkg(v.Channel)
	if p == nil {
		return "暂无安装包"
	}
	return a.installPkg(app, p, v.Channel)
}

// InstallVersion 装所选渠道的某个历史版本（网站下载目录里还留着的那几版），可以用来退回旧版。
func (a *App) InstallVersion(key, version string) string {
	app, err := a.app(key)
	if err != nil {
		return err.Error()
	}
	if app.ManagementOnly || app.Blocked != "" {
		return "当前无下载或使用权限，仅可管理已安装的软件"
	}
	if !a.claim(key, "download") {
		return app.Name + "正在处理，请稍等"
	}
	defer a.setBusy(key, "")
	v := a.view(app, loadSettings(), "")
	if v.Action == "login" {
		return "请先登录再安装"
	}
	if v.Action == "buy" {
		return "请先购买使用权再安装"
	}
	p := app.pkgVersion(v.Channel, version)
	if p == nil {
		return "这个版本已经不提供下载了"
	}
	return a.installPkg(app, p, v.Channel)
}

// installPkg 下载（校验 sha256）→ 排队 → 弹一次 UAC 静默安装。调用方已 claim 并负责 setBusy 清理。
func (a *App) installPkg(app catalogApp, p *pkgInfo, channel string) string {
	key := app.Key
	dirs, err := a.InstallLocations()
	if err != nil {
		return "无法确定盒子目录：" + err.Error()
	}
	token := a.getToken()
	path, err := download(dirs.DownloadDir, token, app, p, func(done, total int64) { a.emit(key, "download", done, total) })
	if err != nil {
		if isCode(err, "TOKEN_INVALID") {
			a.forget(token)
		}
		return err.Error()
	}
	defer os.Remove(path)
	a.waitTurn(key)
	defer a.opMu.Unlock()
	a.setBusy(key, "install")
	a.emit(key, "install", 0, 0)
	regKey, regName := app.regFor(channel)
	target := appInstallDir(dirs.InstallDir, app, channel, findInstalled(regKey, regName))
	if err := runAdmin("box-install", []string{path, app.Kind, app.InstallArgs, target, p.SHA256}, 25*time.Minute); err != nil {
		return "安装" + app.Name + "没有成功：" + err.Error()
	}
	return ""
}

// Uninstall 卸载所选渠道那一份（弹一次 UAC，静默卸载），等注册表项消失。
func (a *App) Uninstall(key string) string {
	app, err := a.app(key)
	if err != nil {
		return err.Error()
	}
	if !a.claim(key, "uninstall") {
		return app.Name + "正在处理，请稍等"
	}
	defer a.setBusy(key, "")
	a.waitTurn(key)
	defer a.opMu.Unlock()
	return a.uninstallChannel(app, a.view(app, loadSettings(), "").Channel)
}

// uninstallChannel 卸载某个渠道那一份。调用方已持有 opMu。
func (a *App) uninstallChannel(app catalogApp, ch string) string {
	rk, rn := app.regFor(ch)
	if !findInstalled(rk, rn).Found {
		return "本机没有装" + app.Name
	}
	a.setBusy(app.Key, "uninstall")
	defer a.setBusy(app.Key, "")
	a.emit(app.Key, "uninstall", 0, 0)
	if err := runAdmin("box-uninstall", []string{rk, rn, app.UninstallArgs}, 25*time.Minute); err != nil {
		return "卸载" + app.Name + "没有成功：" + err.Error()
	}
	// Inno 卸载程序会把自己复制到临时目录再跑，第一段返回时可能还没删完；
	// 测试版自带的卸载程序还会先卸远程组件，最多等 3 分钟
	for i := 0; i < 180 && findInstalled(rk, rn).Found; i++ {
		time.Sleep(time.Second)
	}
	if findInstalled(rk, rn).Found {
		return app.Name + "还在：可能在卸载程序的确认框里点了「否」"
	}
	return ""
}

// RemoveOld 正式版和测试版都装着时，卸载旧的那份；之后盒子显示留下的那份。
func (a *App) RemoveOld(key string) string {
	app, err := a.app(key)
	if err != nil {
		return err.Error()
	}
	if !a.claim(key, "uninstall") {
		return app.Name + "正在处理，请稍等"
	}
	defer a.setBusy(key, "")
	a.waitTurn(key)
	defer a.opMu.Unlock()
	d := findDup(app, findInstalled(app.RegKey, app.RegName), findInstalled(app.BetaRegKey, ""))
	if d == nil {
		return "本机只装了一个版本，不用删"
	}
	if msg := a.uninstallChannel(app, d.OldChannel); msg != "" {
		return msg
	}
	_ = changeSettings(func(st *settings) {
		st.Channels[key] = d.NewChannel
		delete(st.DupKept, key)
	})
	return ""
}

// KeepBoth 两个版本都保留：同样的版本组合不再提示（任一份升级后会再问）。
func (a *App) KeepBoth(key, sig string) {
	_ = changeSettings(func(st *settings) { st.DupKept[key] = sig })
}

// Open 打开已安装的软件。
func (a *App) Open(key string) string {
	app, err := a.app(key)
	if err != nil {
		return err.Error()
	}
	if app.ManagementOnly || app.Blocked != "" {
		return "当前无下载或使用权限，仅可管理已安装的软件"
	}
	ch := a.view(app, loadSettings(), "").Channel
	rk, rn := app.regFor(ch)
	exe := resolveExe(app.exeFor(ch), findInstalled(rk, rn))
	if exe == "" {
		return "找不到" + app.Name + "的程序文件，可以试试重新安装"
	}
	if err := openPath(exe); err != nil {
		return "打开失败：" + err.Error()
	}
	return ""
}
