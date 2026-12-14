package prodlock

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/inidoc"
)

// Inspect 检测一个业务软件的独立网络锁配置。路径不写死盘符。
func Inspect(opt Options) Report {
	exp := opt.Expected
	if exp.Host == "" {
		exp.Host = "192.168.42.41"
	}
	if exp.Port == 0 {
		exp.Port = 7800
	}
	if opt.Now.IsZero() {
		opt.Now = time.Now()
	}

	r := Report{
		ProductKey: opt.ProductKey,
		ExePath:    opt.ExePath,
		Name:       opt.Name,
	}
	exe := strings.TrimSpace(opt.ExePath)
	if exe == "" || isExcludedExe(exe) {
		r.Mode = ModeSharedBox
		r.Level = "warn"
		r.Summary = "不是业务主程序，独立锁配置不适用"
		r.Diagnostic = r.Summary
		return r
	}
	if !fileExists(exe) {
		r.Level = "warn"
		r.Summary = "主程序不存在，无法检测独立锁配置"
		r.Diagnostic = r.Summary
		return r
	}

	dir := dirOf(exe)
	ini := joinInstall(dir, ConfigName)
	tool := joinInstall(dir, ConfigToolName)
	rockey := joinInstall(dir, RockeyName)
	if isForbiddenConfig(ini) {
		ini = ""
	}

	hasTool := fileExists(tool)
	hasIni := fileExists(ini) && !isForbiddenConfig(ini)
	r.HasConfigTool = hasTool
	if hasTool {
		r.ConfigToolPath = tool
	}
	if fileExists(rockey) {
		r.RockeyPath = rockey
	}
	r.LogPath = findLogPath(dir)
	r.Running = processRunningFn(exe)

	rf := loadRockey(r.RockeyPath)
	r.AreaID = rf.AreaID
	r.RockeyInfo = rf.RockeyInfo
	r.RunMode = rf.RunMode

	r.Profile = detectProfile(exe, firstNonEmpty(opt.ProductName, productName(exe)), rf.SoftID)
	r.SoftwareID = defaultSoftID(r.Profile, rf.SoftID)
	r.Name = displayName(opt, r.Profile)
	if r.ProductKey == "" {
		r.ProductKey = normalizeKey(exe)
	}

	switch {
	case hasIni:
		r.Mode = ModeIndependent
		r.ConfigPath = ini
	case hasTool:
		r.Mode = ModeIndependentMissingINI
		r.ConfigPath = ini
		r.Level = "warn"
		r.NeedRepair = false
		r.CanRepair = false
		r.Summary = r.Name + " 有官方配置程序，但同目录还没有 jencli.ini，不能凭空新建。请打开配置程序保存一次。"
		r.Diagnostic = r.Summary
		fillAuth(&r, opt.Auth)
		r.ServerReachable = reachable(opt, exp)
		return r
	default:
		r.Mode = ModeSharedBox
		r.Level = "ok"
		r.NeedRepair = false
		r.CanRepair = false
		r.Summary = r.Name + " 共用盒子网络锁，请到「网络锁设置」页检测 PmNet。"
		r.Diagnostic = r.Summary
		fillAuth(&r, opt.Auth)
		return r
	}

	doc, err := inidoc.Load(ini)
	if err != nil {
		r.Level = "bad"
		r.Summary = "读 jencli.ini 失败: " + err.Error()
		r.Diagnostic = r.Summary
		return r
	}
	r.LoadNetURL, _ = doc.Get(secURL, keyURL)
	r.Online, _ = doc.Get(secEnc, keyOnline)
	r.ZjLock, _ = doc.Get(secEnc, keyZjLock)
	r.CheckMode, _ = doc.Get(secOnline, keyCheck)
	r.AutoSearch, _ = doc.Get(secOnline, keySearch)

	r.ServerConfigured = urlOK(r.LoadNetURL, exp)
	r.NewNetLockEnabled = r.Online == wantOnline
	r.NeedRepair = !r.ServerConfigured || !r.NewNetLockEnabled
	r.CanRepair = r.NeedRepair && !r.Running
	r.ServerReachable = reachable(opt, exp)
	r.LearningVersionDetected = learningAfter(r.LogPath, opt.LaunchAfter, opt.LogSizeBefore)
	fillAuth(&r, opt.Auth)
	r.Diagnostic = diagnoseText(r, exp)
	r.Summary, r.Level = summarize(r, exp)
	return r
}

// InspectAll 对已安装产品批量检测。TCP 只测一次。
func InspectAll(products []Product, exp Expected, auth AuthContext, tcpTimeout time.Duration) []Report {
	if tcpTimeout <= 0 {
		tcpTimeout = 3 * time.Second
	}
	ok := testTCP(exp.Host, exp.Port, tcpTimeout)
	out := make([]Report, 0, len(products))
	for _, p := range products {
		out = append(out, Inspect(Options{
			ExePath:         p.ExePath,
			Name:            p.Name,
			ProductKey:      p.ProductKey,
			Expected:        exp,
			Auth:            auth,
			SkipTCP:         true,
			CachedReachable: &ok,
		}))
	}
	return out
}

func reachable(opt Options, exp Expected) bool {
	if opt.CachedReachable != nil {
		return *opt.CachedReachable
	}
	if opt.SkipTCP {
		return false
	}
	to := opt.TCPTimeout
	if to <= 0 {
		to = 3 * time.Second
	}
	return testTCP(exp.Host, exp.Port, to)
}

func fillAuth(r *Report, auth AuthContext) {
	if !auth.Known {
		r.Authorized = nil
		r.AuthText = "尚未检测/读锁，不能判断是否已购买授权"
		return
	}
	if r.SoftwareID <= 0 {
		r.Authorized = nil
		r.AuthText = "未读到 SoftId，无法对照授权"
		return
	}
	id := itoa(r.SoftwareID)
	for _, s := range auth.Items {
		if strings.TrimSpace(s.SoftID) != id {
			continue
		}
		ok := true
		r.Authorized = &ok
		r.AuthText = formatAuth(s)
		return
	}
	no := false
	r.Authorized = &no
	r.AuthText = "锁授权清单中没有软件 ID " + id + "（不要据此改 ini，先核对 SoftId 与读锁）"
}

func formatAuth(s AuthItem) string {
	name := strings.TrimSpace(s.SoftName)
	if name == "" {
		name = "软件 ID " + s.SoftID
	}
	var b strings.Builder
	b.WriteString(name)
	if s.Total != nil {
		fmt.Fprintf(&b, "：%d节点", *s.Total)
	}
	if strings.TrimSpace(s.Expire) != "" {
		b.WriteString("，至" + strings.TrimSpace(s.Expire))
	}
	return b.String()
}

func diagnoseText(r Report, exp Expected) string {
	var parts []string
	authOK := r.Authorized != nil && *r.Authorized
	if authOK && strings.TrimSpace(r.LoadNetURL) == "" {
		parts = append(parts, r.Name+"独立网络锁未设置服务器")
	}
	if authOK && r.Online != wantOnline {
		parts = append(parts, "未启用网络锁（新）")
	}
	if r.NeedRepair && r.LearningVersionDetected {
		parts = append(parts, "本次启动日志出现学习版，独立网络锁配置未设置")
	}
	if !r.NeedRepair && r.ServerReachable && r.LearningVersionDetected {
		parts = append(parts, "配置正确且服务器可达，但本次仍出现学习版：检查节点占用、地区、版本和软件ID匹配")
	}
	if !authOK && r.Authorized != nil && r.NeedRepair {
		parts = append(parts, "配置不对；授权清单里也没有该 SoftId")
	}
	if r.Running && r.NeedRepair {
		parts = append(parts, "主程序正在运行，请先关闭再修复")
	}
	if len(parts) == 0 {
		if r.NeedRepair {
			return r.Name + " 独立网络锁配置与当前锁主机不一致"
		}
		return r.Name + " 独立网络锁配置正确"
	}
	return strings.Join(parts, "；")
}

func summarize(r Report, exp Expected) (string, string) {
	if r.NeedRepair {
		level := "bad"
		s := r.Diagnostic
		if r.Running {
			s += "（请先关闭主程序）"
		}
		return s, level
	}
	if r.LearningVersionDetected {
		return r.Diagnostic, "bad"
	}
	if !r.ServerReachable {
		return fmt.Sprintf("配置正确，但服务器 %s:%d 暂时无法连接", exp.Host, exp.Port), "warn"
	}
	return r.Name + " 独立网络锁类型与服务器地址正确", "ok"
}

func parseServer(load string) (string, int) {
	u, err := url.Parse(strings.TrimSpace(load))
	if err != nil || u.Host == "" {
		return "", 0
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			return host, 443
		}
		return host, 80
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return host, 0
	}
	return host, n
}

func urlOK(got string, exp Expected) bool {
	h, p := parseServer(got)
	return strings.EqualFold(h, exp.Host) && p == exp.Port
}

func testTCP(host string, port int, timeout time.Duration) bool {
	if host == "" || port <= 0 || timeout <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
