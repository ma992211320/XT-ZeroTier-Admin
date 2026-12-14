package main

// 盒子的判断逻辑（不碰系统，单测覆盖）：某个软件选了正式版还是测试版、该显示「安装 / 更新 / 切换 / 登录 / 购买」哪个按钮、
// 打开时用哪个 exe、卸载命令行怎么拆。

import (
	"os"
	"path/filepath"
	"strings"

	"pinming-remote/internal/update"
)

// pkgInfo 清单里某个渠道的安装包。没有下载权限时 URL、SHA256 为空。
type pkgInfo struct {
	Version     string `json:"version"`
	Size        int64  `json:"size"`
	PublishedAt string `json:"published_at"`
	SHA256      string `json:"sha256"`
	URL         string `json:"url"`
	// History 下载目录里还留着的旧版本（网站每个渠道只留最近几版），新的在前，不含最新版。
	History []pkgInfo `json:"history,omitempty"`
}

// HistoryView 历史版本窗口里的一行。
type HistoryView struct {
	Version     string  `json:"version"`
	SizeMB      float64 `json:"sizeMb"`
	PublishedAt string  `json:"publishedAt"`
	Current     bool    `json:"current"` // 本机装的就是这一版
	CanGet      bool    `json:"canGet"`  // 有下载权限
}

// catalogApp 网站 /api/box/catalog 返回的一个软件（后台「XT盒子」配置）。
type catalogApp struct {
	ManagementOnly bool     `json:"management_only"`
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	Summary        string   `json:"summary"`
	Icon           string   `json:"icon"`
	OSNote         string   `json:"os_note"`
	Category       string   `json:"category"` // common 通用 / server 服务端 / client 用户端
	Kind           string   `json:"kind"`     // setup / msi
	Blocked        string   `json:"blocked"`
	BuyPath        string   `json:"buy_path"`
	NeedTier       string   `json:"need_tier"`   // pro / ultra：会员等级够或单独买过才能下载
	BlockText      string   `json:"block_text"`  // 不能下载的原因（给用户看）
	MemberPath     string   `json:"member_path"` // 会员页（带弹窗参数）
	Stable         *pkgInfo `json:"stable"`
	Beta           *pkgInfo `json:"beta"`
	RegKey         string   `json:"reg_key"`
	RegName        string   `json:"reg_name"`
	ExeName        string   `json:"exe_name"`
	BetaRegKey     string   `json:"beta_reg_key"`
	BetaExeName    string   `json:"beta_exe_name"`
	InstallArgs    string   `json:"install_args"`
	UninstallArgs  string   `json:"uninstall_args"`
	SSO            bool     `json:"sso"`
}

// installed 本机注册表里查到的安装信息。
type installed struct {
	Found     bool
	Name      string
	Version   string
	Location  string
	Uninstall string
	Icon      string
}

// AppView 给前端的一张卡片。
type AppView struct {
	ManagementOnly bool    `json:"managementOnly"`
	Key            string  `json:"key"`
	Name           string  `json:"name"`
	Summary        string  `json:"summary"`
	Icon           string  `json:"icon"`
	OSNote         string  `json:"osNote"`
	Category       string  `json:"category"`
	Channel        string  `json:"channel"` // stable / beta
	HasBeta        bool    `json:"hasBeta"`
	HasStable      bool    `json:"hasStable"`
	Installed      bool    `json:"installed"`
	Current        string  `json:"current"` // 本机版本
	Latest         string  `json:"latest"`  // 所选渠道最新版本
	SizeMB         float64 `json:"sizeMb"`
	// Action 主按钮：install 安装 / update 更新 / switch 换成所选渠道 / login 要登录 / buy 要购买 / none 不用动
	Action  string `json:"action"`
	CanOpen bool   `json:"canOpen"`
	SSO     bool   `json:"sso"`
	Busy    string `json:"busy"` // 正在进行的操作
	// 不能下载时（Action=buy）：需要的会员等级、原因、单独购买和会员页的地址
	NeedTier   string `json:"needTier"`
	BlockText  string `json:"blockText"`
	BuyPath    string `json:"buyPath"`
	MemberPath string `json:"memberPath"`
	// Dup 正式版和测试版各自独立安装、本机两份都在时，哪份旧（建议卸载）
	Dup *DupView `json:"dup"`
	// Portable 本机装了安装版，开机自启却指向绿色版（建议删绿色版、自启改到安装版）
	Portable *PortableView `json:"portable"`
	// History 所选渠道可以装的历史版本（最新版之外的）
	History []HistoryView `json:"history"`
}

// PortableView 开机自启里的绿色版。Sig 是绿色版路径，选「保留」后同一路径不再提示。
type PortableView struct {
	Exe  string `json:"exe"`
	Sig  string `json:"sig"`
	Kept bool   `json:"kept"`
}

// runEntry 开机自启（注册表 Run）里的一项。Root：HKCU / HKLM / HKLM32。
type runEntry struct {
	Root  string
	Name  string
	Value string
}

// sameWinPath Windows 路径比较：不分大小写、斜杠方向，去掉引号。
func sameWinPath(a, b string) bool {
	norm := func(s string) string {
		return strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.Trim(strings.TrimSpace(s), `"`), "/", `\`), `\`))
	}
	return a != "" && b != "" && norm(a) == norm(b)
}

// underDir 路径在不在某个目录里（含子目录）。
func underDir(path, dir string) bool {
	if dir == "" {
		return false
	}
	p := strings.ToLower(strings.ReplaceAll(strings.Trim(path, `"`), "/", `\`))
	d := strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.Trim(dir, `"`), "/", `\`), `\`)) + `\`
	return strings.HasPrefix(p, d)
}

// isPortableOf 自启项指向的程序是不是这个软件的绿色版：程序名或原始文件名（版本信息 OriginalFilename）
// 等于软件的 exe 名，但不是安装版那份、也不在任何安装目录里。
func isPortableOf(target, origName, exeName, installedExe string, installDirs ...string) bool {
	if target == "" || exeName == "" || sameWinPath(target, installedExe) {
		return false
	}
	for _, d := range installDirs {
		if underDir(target, d) {
			return false
		}
	}
	base := target[strings.LastIndexAny(target, `\/`)+1:]
	return strings.EqualFold(base, exeName) || strings.EqualFold(strings.TrimSpace(origName), exeName)
}

// runCommand 自启命令换成安装版，保留原来的参数（如 -tray）。
func runCommand(installedExe, oldValue string) string {
	_, args := splitCommand(oldValue)
	cmd := `"` + installedExe + `"`
	if args != "" {
		cmd += " " + args
	}
	return cmd
}

// DupView 同一软件装了两个版本。Sig 是两份版本号的组合，用户选「保留」后同样的组合不再提示。
type DupView struct {
	OldChannel string `json:"oldChannel"`
	OldVersion string `json:"oldVersion"`
	NewChannel string `json:"newChannel"`
	NewVersion string `json:"newVersion"`
	Sig        string `json:"sig"`
	Kept       bool   `json:"kept"`
}

// findDup 两份都装着时，版本低的是旧版；一样高时留正式版、删测试版。
func findDup(c catalogApp, stable, beta installed) *DupView {
	if !c.separateBeta() || !stable.Found || !beta.Found {
		return nil
	}
	d := &DupView{OldChannel: "beta", OldVersion: beta.Version, NewChannel: "stable", NewVersion: stable.Version}
	if update.CompareVersions(beta.Version, stable.Version) > 0 {
		d = &DupView{OldChannel: "stable", OldVersion: stable.Version, NewChannel: "beta", NewVersion: beta.Version}
	}
	d.Sig = stable.Version + "|" + beta.Version
	return d
}

func isBetaVersion(v string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(v)), "CS")
}

// separateBeta 测试版与正式版是不是两份独立安装（各自的注册表项，如 XT远程修复助手）。
func (c catalogApp) separateBeta() bool { return c.BetaRegKey != "" }

// regFor 所选渠道在注册表里怎么找。
func (c catalogApp) regFor(channel string) (key, name string) {
	if channel == "beta" && c.separateBeta() {
		return c.BetaRegKey, ""
	}
	return c.RegKey, c.RegName
}

func (c catalogApp) exeFor(channel string) string {
	if channel == "beta" && c.BetaExeName != "" {
		return c.BetaExeName
	}
	return c.ExeName
}

// pkgVersion 所选渠道的某个历史版本，找不到返回 nil。
func (c catalogApp) pkgVersion(channel, version string) *pkgInfo {
	p := c.pkg(channel)
	if p == nil {
		return nil
	}
	for i := range p.History {
		if p.History[i].Version == version {
			return &p.History[i]
		}
	}
	return nil
}

func (c catalogApp) pkg(channel string) *pkgInfo {
	if channel == "beta" {
		return c.Beta
	}
	return c.Stable
}

// pickChannel 用户选过就用选的；没选过看本机装的是不是测试版；所选渠道没有安装包而另一个有，就用另一个。
func pickChannel(c catalogApp, saved string, stable, beta installed) string {
	ch := saved
	if ch != "stable" && ch != "beta" {
		ch = "stable"
		if c.separateBeta() {
			if beta.Found && !stable.Found {
				ch = "beta"
			}
		} else if stable.Found && isBetaVersion(stable.Version) {
			ch = "beta"
		}
	}
	if c.pkg(ch) == nil {
		if ch == "beta" && c.Stable != nil {
			return "stable"
		}
		if ch == "stable" && c.Beta != nil {
			return "beta"
		}
	}
	return ch
}

// buildView inst 是所选渠道对应的安装（独立测试版时是测试版那份）。
func buildView(c catalogApp, channel string, inst installed) AppView {
	v := AppView{Key: c.Key, Name: c.Name, Summary: c.Summary, Icon: c.Icon, OSNote: c.OSNote, Category: c.Category, Channel: channel,
		HasBeta: c.Beta != nil, HasStable: c.Stable != nil, Installed: inst.Found, Current: inst.Version, SSO: c.SSO, Action: "none",
		NeedTier: c.NeedTier, BlockText: c.BlockText, BuyPath: c.BuyPath, MemberPath: c.MemberPath}
	p := c.pkg(channel)
	v.History = []HistoryView{}
	if p != nil {
		v.Latest = p.Version
		v.SizeMB = float64(p.Size) / 1024 / 1024
		for _, h := range p.History {
			v.History = append(v.History, HistoryView{Version: h.Version, SizeMB: float64(h.Size) / 1024 / 1024, PublishedAt: h.PublishedAt,
				Current: inst.Found && update.CompareVersions(h.Version, inst.Version) == 0, CanGet: h.URL != "" && h.SHA256 != ""})
		}
	}
	v.CanOpen = inst.Found && resolveExe(c.exeFor(channel), inst) != ""
	switch {
	case p == nil:
	case !inst.Found:
		v.Action = "install"
	case !c.separateBeta() && isBetaVersion(inst.Version) != (channel == "beta"):
		v.Action = "switch"
	case update.CompareVersions(p.Version, inst.Version) > 0:
		v.Action = "update"
	}
	if v.Action != "none" && c.Blocked != "" {
		if c.Blocked == "purchase" {
			v.Action = "buy"
		} else {
			v.Action = "login"
		}
	}
	return v
}

// expandEnv 展开 Windows 风格的 %VAR%（如 %ProgramFiles(x86)%），不认识的原样保留。
func expandEnv(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		j := strings.IndexByte(s[i+1:], '%')
		if j < 0 {
			b.WriteString(s)
			return b.String()
		}
		name := s[i+1 : i+1+j]
		b.WriteString(s[:i])
		if val, ok := os.LookupEnv(name); ok && name != "" {
			b.WriteString(val)
		} else {
			b.WriteString(s[i : i+2+j])
		}
		s = s[i+2+j:]
	}
}

// resolveExe 打开用的 exe：绝对路径（可带 %变量%）直接用；否则放在安装目录下，安装目录不知道就看图标所在目录。文件不在返回空。
func resolveExe(exe string, inst installed) string {
	exe = strings.TrimSpace(expandEnv(exe))
	if exe == "" {
		return ""
	}
	var path string
	switch {
	case isAbsWin(exe):
		path = exe
	case inst.Location != "":
		path = joinWin(inst.Location, exe)
	case inst.Icon != "":
		icon, _, _ := strings.Cut(strings.Trim(inst.Icon, `"`), ",")
		path = joinWin(winDir(strings.Trim(icon, `"`)), exe)
	default:
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

func isAbsWin(p string) bool {
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`) || filepath.IsAbs(p)
}

func joinWin(dir, name string) string {
	dir = strings.TrimRight(strings.Trim(dir, `"`), `\/`)
	sep := `\`
	if !strings.Contains(dir, `\`) && strings.Contains(dir, "/") {
		sep = "/"
	}
	return dir + sep + name
}

func winDir(p string) string {
	i := strings.LastIndexAny(p, `\/`)
	if i < 0 {
		return ""
	}
	return p[:i]
}

// splitCommand 把注册表里的 UninstallString 拆成程序和其余参数：`"C:\a b\unins000.exe" /x` → (`C:\a b\unins000.exe`, `/x`)。
func splitCommand(s string) (exe, rest string) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, `"`) {
		if end := strings.Index(s[1:], `"`); end >= 0 {
			return s[1 : 1+end], strings.TrimSpace(s[2+end:])
		}
		return strings.Trim(s, `"`), ""
	}
	// 不带引号且路径有空格：从左往右找第一个以 .exe 结尾的位置
	low := strings.ToLower(s)
	if i := strings.Index(low, ".exe"); i >= 0 && (i+4 == len(s) || s[i+4] == ' ') {
		return s[:i+4], strings.TrimSpace(s[i+4:])
	}
	exe, rest, _ = strings.Cut(s, " ")
	return exe, strings.TrimSpace(rest)
}

// uninstallCommand 拼卸载命令行。MSI 登记的常是 MsiExec.exe /I{…}（修改），换成 /X 才是卸载。
func uninstallCommand(uninstall, extra string) (exe, cmdline string) {
	exe, rest := splitCommand(uninstall)
	if strings.EqualFold(filepath.Base(strings.ReplaceAll(exe, `\`, "/")), "msiexec.exe") || strings.EqualFold(exe, "msiexec") {
		if strings.HasPrefix(strings.ToUpper(rest), "/I{") {
			rest = "/X" + rest[2:]
		}
	}
	cmdline = `"` + exe + `"`
	if rest != "" {
		cmdline += " " + rest
	}
	if extra = strings.TrimSpace(extra); extra != "" {
		cmdline += " " + extra
	}
	return exe, cmdline
}
