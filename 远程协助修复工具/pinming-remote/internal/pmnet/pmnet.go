// Package pmnet 检测并修复品茗盒子主程序同目录的 jencli.ini（网络锁类型与服务器）。
// 主配置必须取 PmNet.exe 旁边的 jencli.ini，绝不改 Tools\LockTool / Tools\RockTool。
// 安装目录因机器而异，按运行中的进程 → 注册表 → 全盘符已知相对路径定位，不做全盘递归。
package pmnet

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/inidoc"
	"pinming-remote/internal/pmpath"
)

// 必须改对的两项；其余三项不对也一并修，日志分开记。
const (
	secURL     = "ComponentUrl"
	keyURL     = "LoadNetUrl"
	secEnc     = "EncryptTypeSet"
	keyOnline  = "Online"
	keyZjLock  = "ZjLock"
	secOnline  = "OnlineParamSet"
	keyCheck   = "CheckNetLockWhenLocalLockEnabled"
	keySearch  = "AutoSearch"
	wantOnline = "1"
	wantZj     = "1"
	wantCheck  = "2"
	wantSearch = "0"
)

// Expected 期望的锁主机（来自协助端设置，不写死盘符或某一台机器的安装路径）。
type Expected struct {
	Host string
	Port int
}

// URL 拼 LoadNetUrl。
func (e Expected) URL() string {
	return fmt.Sprintf("http://%s:%d", strings.TrimSpace(e.Host), e.Port)
}

// Item 一项检测。
type Item struct {
	Name     string `json:"name"`
	Current  string `json:"current"`
	Expected string `json:"expected"`
	Status   string `json:"status"` // ok / warn / bad
	Message  string `json:"message"`
}

// Report 一次检测结果。
type Report struct {
	ExePath     string   `json:"exePath"`
	ConfigPath  string   `json:"configPath"`
	FileVersion string   `json:"fileVersion"`
	Running     bool     `json:"running"`
	Candidates  []string `json:"candidates"`
	LoadNetURL  string   `json:"loadNetUrl"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	Online      string   `json:"online"`
	ZjLock      string   `json:"zjLock"`
	CheckMode   string   `json:"checkMode"`
	AutoSearch  string   `json:"autoSearch"`
	Items       []Item   `json:"items"`
	PingOK      bool     `json:"pingOk"`
	TCPOK       bool     `json:"tcpOk"`
	NeedRepair  bool     `json:"needRepair"`
	CanRepair   bool     `json:"canRepair"`
	Summary     string   `json:"summary"`
	Level       string   `json:"level"` // ok / warn / bad
}

// Inspect 定位并检测。hint 可为 ReadLock.exe / 盒子目录，用来向上找 PmNet.exe。
func Inspect(hint string, exp Expected, tcpTimeout time.Duration) Report {
	if exp.Host == "" {
		exp.Host = "192.168.42.41"
	}
	if exp.Port == 0 {
		exp.Port = 7800
	}
	if tcpTimeout <= 0 {
		tcpTimeout = 3 * time.Second
	}

	r := Report{Candidates: findAll(hint)}
	exe := pick(r.Candidates)
	if exe == "" {
		r.Level, r.Summary = "bad", "未找到 PmNet.exe（已按注册表和各盘 PinMing\\PMSS 查找，未做全盘扫描）"
		r.Items = []Item{{Name: "PmNet.exe", Status: "bad", Expected: "已安装", Message: r.Summary}}
		return r
	}
	r.ExePath = exe
	r.FileVersion = fileVersion(exe)
	r.Running = processRunning(exe)
	r.ConfigPath = filepath.Join(filepath.Dir(exe), "jencli.ini")

	items := []Item{{
		Name: "PmNet.exe", Current: exe, Expected: "已找到", Status: "ok",
		Message: "版本 " + orDash(r.FileVersion),
	}}

	if _, err := os.Stat(r.ConfigPath); err != nil {
		r.Level, r.Summary = "bad", "已找到 PmNet.exe，但同目录没有 jencli.ini"
		items = append(items, Item{Name: "主配置文件", Current: r.ConfigPath, Expected: "jencli.ini", Status: "bad", Message: r.Summary})
		r.Items = items
		return r
	}
	items = append(items, Item{Name: "主配置文件", Current: r.ConfigPath, Expected: "已找到", Status: "ok", Message: "PmNet.exe 同目录"})

	doc, err := inidoc.Load(r.ConfigPath)
	if err != nil {
		r.Level, r.Summary = "bad", "读 jencli.ini 失败: "+err.Error()
		r.Items = append(items, Item{Name: "主配置文件", Status: "bad", Message: r.Summary})
		return r
	}

	r.LoadNetURL, _ = doc.Get(secURL, keyURL)
	r.Online, _ = doc.Get(secEnc, keyOnline)
	r.ZjLock, _ = doc.Get(secEnc, keyZjLock)
	r.CheckMode, _ = doc.Get(secOnline, keyCheck)
	r.AutoSearch, _ = doc.Get(secOnline, keySearch)
	r.Host, r.Port = parseServer(r.LoadNetURL)

	items = append(items,
		cmp("网络锁类型", r.Online, wantOnline, "EncryptTypeSet.Online=1 表示网络锁（新）"),
		cmp("服务器地址", displayHost(r.LoadNetURL, r.Host), exp.Host, "ComponentUrl.LoadNetUrl 的主机"),
		cmp("服务器端口", displayPort(r.LoadNetURL, r.Port), strconv.Itoa(exp.Port), "ComponentUrl.LoadNetUrl 的端口"),
		cmp("加密锁支持", r.ZjLock, wantZj, "EncryptTypeSet.ZjLock"),
		cmp("网络锁检查模式", r.CheckMode, wantCheck, "OnlineParamSet.CheckNetLockWhenLocalLockEnabled"),
		cmp("自动搜索", r.AutoSearch, wantSearch, "OnlineParamSet.AutoSearch=0 表示使用指定服务器"),
	)

	coreBad := r.Online != wantOnline || !urlOK(r.LoadNetURL, exp)
	auxBad := r.ZjLock != wantZj || r.CheckMode != wantCheck || r.AutoSearch != wantSearch
	r.NeedRepair = coreBad || auxBad
	r.CanRepair = r.NeedRepair && !r.Running

	r.PingOK = pingHost(exp.Host)
	r.TCPOK = testTCP(exp.Host, exp.Port, tcpTimeout)
	conn := "warn"
	connMsg := fmt.Sprintf("Ping %v，TCP %s:%d %v（Ping 失败可忽略，以 TCP 为准）", r.PingOK, exp.Host, exp.Port, r.TCPOK)
	if r.TCPOK {
		conn = "ok"
	}
	items = append(items, Item{Name: "连接测试", Current: fmt.Sprintf("ping=%v tcp=%v", r.PingOK, r.TCPOK), Expected: "TCP 通", Status: conn, Message: connMsg})

	r.Items = items
	switch {
	case coreBad || auxBad:
		r.Level = "bad"
		r.Summary = "本机 jencli.ini 与目标锁主机不一致，可备份后一键修复"
		if r.Running {
			r.Summary += "（请先关闭 PmNet.exe）"
		}
	case !r.TCPOK:
		r.Level = "warn"
		r.Summary = fmt.Sprintf("配置正确，但服务器 %s:%d 暂时无法连接", exp.Host, exp.Port)
	default:
		r.Level = "ok"
		r.Summary = "本机网络锁类型与服务器地址正确"
	}
	return r
}

// Preview 修复前给用户看的确认文案。
func Preview(hint string, exp Expected) string {
	r := Inspect(hint, exp, 0)
	if r.ConfigPath == "" {
		return r.Summary
	}
	bak := backupName(r.ConfigPath, time.Now())
	var b strings.Builder
	b.WriteString("即将修改（先备份，不强制结束 PmNet.exe）：\n\n")
	writeDiff(&b, keyURL, r.LoadNetURL, exp.URL())
	writeDiff(&b, keyOnline, r.Online, wantOnline)
	writeDiff(&b, keyZjLock, r.ZjLock, wantZj)
	writeDiff(&b, keyCheck, r.CheckMode, wantCheck)
	writeDiff(&b, keySearch, r.AutoSearch, wantSearch)
	b.WriteString("\n原配置将备份为：\n")
	b.WriteString(bak)
	if r.Running {
		b.WriteString("\n\nPmNet.exe 正在运行，请先关闭后再修复。")
	}
	return b.String()
}

// Repair 备份后只改目标键。PmNet 在跑则拒绝。want 为空时用 Inspect 的期望。
func Repair(hint string, exp Expected) (string, error) {
	r := Inspect(hint, exp, 500*time.Millisecond)
	if r.ExePath == "" || r.ConfigPath == "" {
		return "", errors.New(r.Summary)
	}
	if _, err := os.Stat(r.ConfigPath); err != nil {
		return "", errors.New("主配置文件不存在: " + r.ConfigPath)
	}
	if r.Running {
		return "", errors.New("PmNet.exe 正在运行，请先关闭后再修复（不会强制结束）")
	}
	if !r.NeedRepair {
		return "配置已是目标值，无需修改。", nil
	}

	bak := backupName(r.ConfigPath, time.Now())
	if err := copyFile(r.ConfigPath, bak); err != nil {
		return "", fmt.Errorf("备份失败: %w", err)
	}

	doc, err := inidoc.Load(r.ConfigPath)
	if err != nil {
		return "", err
	}
	before := snapshot(doc)
	doc.Set(secURL, keyURL, exp.URL())
	doc.Set(secEnc, keyOnline, wantOnline)
	doc.Set(secEnc, keyZjLock, wantZj)
	doc.Set(secOnline, keyCheck, wantCheck)
	doc.Set(secOnline, keySearch, wantSearch)

	tmp := r.ConfigPath + ".tmp"
	if err := doc.WriteFile(tmp); err != nil {
		return "", fmt.Errorf("写临时文件失败: %w", err)
	}
	chk, err := inidoc.Load(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("校验临时文件失败: %w", err)
	}
	if v, _ := chk.Get(secURL, keyURL); v != exp.URL() {
		_ = os.Remove(tmp)
		return "", errors.New("临时文件校验未通过，原文件未改")
	}
	if err := replaceFile(tmp, r.ConfigPath); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("替换配置失败（原文件应仍在，备份在 %s）: %w", bak, err)
	}

	afterDoc, err := inidoc.Load(r.ConfigPath)
	if err != nil {
		return "", fmt.Errorf("修复后回读失败: %w", err)
	}
	after := snapshot(afterDoc)
	again := Inspect(hint, exp, 3*time.Second)
	logRepair(r, exp, bak, before, after, again)

	msg := "配置已修复并回读验证。"
	if !again.TCPOK {
		msg = fmt.Sprintf("配置修复成功，但服务器 %s:%d 暂时无法连接。请检查服务器服务状态和防火墙。", exp.Host, exp.Port)
	}
	msg += " 备份：" + bak
	return msg, nil
}

func findAll(hint string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = filepath.Clean(p)
		if p == "" || seen[strings.ToLower(p)] || isAuxTool(p) {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		seen[strings.ToLower(p)] = true
		out = append(out, p)
	}

	if p := runningPmNet(); p != "" {
		add(p)
	}
	for _, d := range walkUpHint(hint) {
		add(filepath.Join(d, "PmNet.exe"))
	}
	for _, loc := range pmpath.PinmingProducts() {
		if loc.Location == "" {
			continue
		}
		add(filepath.Join(loc.Location, "PmNet.exe"))
		matches, _ := filepath.Glob(filepath.Join(loc.Location, "*", "PmNet.exe"))
		for _, m := range matches {
			add(m)
		}
	}
	for _, root := range pmpath.LogicalDrives() {
		for _, rel := range pmNetGlobs {
			matches, _ := filepath.Glob(filepath.Join(append([]string{root}, rel...)...))
			for _, m := range matches {
				add(m)
			}
		}
	}
	return out
}

// pmNetGlobs 每盘只扫已知相对路径（* 匹配「品茗盒子+」），不递归整盘。
var pmNetGlobs = [][]string{
	{"PinMing", "PMSS", "PmNet.exe"},
	{"PinMing", "PMSS", "*", "PmNet.exe"},
	{"Program Files", "PinMing", "PMSS", "PmNet.exe"},
	{"Program Files", "PinMing", "PMSS", "*", "PmNet.exe"},
	{"Program Files (x86)", "PinMing", "PMSS", "PmNet.exe"},
	{"Program Files (x86)", "PinMing", "PMSS", "*", "PmNet.exe"},
	{"Program Files", "PinMing", "*", "PmNet.exe"},
	{"Program Files (x86)", "PinMing", "*", "PmNet.exe"},
	{"品茗软件", "PMSS", "*", "PmNet.exe"},
	{"品茗软件", "*", "PmNet.exe"},
}

func walkUpHint(hint string) []string {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return nil
	}
	st, err := os.Stat(hint)
	if err != nil {
		return nil
	}
	dir := hint
	if !st.IsDir() {
		dir = filepath.Dir(hint)
	}
	var dirs []string
	for i := 0; i < 6; i++ {
		dirs = append(dirs, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return dirs
}

func isAuxTool(exe string) bool {
	p := strings.ToLower(filepath.ToSlash(exe))
	return strings.Contains(p, "/tools/locktool/") || strings.Contains(p, "/tools/rocktool/")
}

func pick(cands []string) string {
	best := ""
	var bestMod int64
	for _, p := range cands {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if m := st.ModTime().Unix(); m >= bestMod {
			best, bestMod = p, m
		}
	}
	return best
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

func displayHost(raw, host string) string {
	if host != "" {
		return host
	}
	if strings.TrimSpace(raw) == "" {
		return "（缺）"
	}
	return "无法解析: " + raw
}

func displayPort(raw string, port int) string {
	if port > 0 {
		return strconv.Itoa(port)
	}
	if strings.TrimSpace(raw) == "" {
		return "（缺）"
	}
	return "无法解析"
}

func cmp(name, cur, want, msg string) Item {
	if cur == want {
		return Item{Name: name, Current: cur, Expected: want, Status: "ok", Message: msg}
	}
	if cur == "" {
		cur = "（缺）"
	}
	return Item{Name: name, Current: cur, Expected: want, Status: "bad", Message: msg}
}

func writeDiff(b *strings.Builder, key, cur, want string) {
	if cur == want {
		return
	}
	if cur == "" {
		cur = "（缺）"
	}
	fmt.Fprintf(b, "%s:\n%s\n→ %s\n\n", key, cur, want)
}

func snapshot(doc *inidoc.Document) map[string]string {
	keys := [][2]string{{secURL, keyURL}, {secEnc, keyOnline}, {secEnc, keyZjLock}, {secOnline, keyCheck}, {secOnline, keySearch}}
	m := map[string]string{}
	for _, k := range keys {
		v, _ := doc.Get(k[0], k[1])
		m[k[0]+"."+k[1]] = v
	}
	return m
}

func backupName(path string, t time.Time) string {
	return path + "." + t.Format("20060102_150405") + ".bak"
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

func replaceFile(tmp, dest string) error {
	if err := os.Rename(tmp, dest); err == nil {
		return nil
	}
	if err := os.Remove(dest); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func testTCP(host string, port int, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
