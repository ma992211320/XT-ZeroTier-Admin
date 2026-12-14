package meshdesk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
	"pinming-remote/internal/meshbrowsercheck"
	"pinming-remote/internal/meshdns"
	"pinming-remote/internal/meshpreflight"
	"pinming-remote/internal/meshrule"
)

type preflightCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}
type preflightReport struct {
	UpdatedAt   string                   `json:"updatedAt"`
	Gateway     string                   `json:"gateway"`
	Label       string                   `json:"label"`
	Checks      []preflightCheck         `json:"checks"`
	Traces      []meshpreflight.Trace    `json:"traces"`
	Consistency string                   `json:"consistency"`
	Processes   []meshpreflight.Process  `json:"processes"`
	Browser     *meshbrowsercheck.Report `json:"browser,omitempty"`
	BrowserPath string                   `json:"browserPath,omitempty"`
}

func freshStatus(value string) bool {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02 15:04:05", value, time.Local)
	}
	age := time.Since(t)
	return err == nil && age >= -5*time.Second && age <= 90*time.Second
}

func protectionConfirmed(settings meshrule.Settings, status protectionStatus) bool {
	a, _ := json.Marshal(settings.Applications)
	b, _ := json.Marshal(status.Applications)
	return status.Owner != "clash" && len(settings.Applications) > 0 && bytes.Equal(a, b) && status.Enabled && status.Armed && status.Error == "" && freshStatus(status.UpdatedAt)
}

func browserContext(st routeStatus, settings meshrule.Settings) string {
	raw, _ := json.Marshal(struct {
		Gateway, NetworkID, Since string
		Apps                      []meshrule.ApplicationPolicy
	}{st.Gateway, st.NetworkID, st.Since, settings.Applications})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (a *App) ApplicationPreflight() preflightReport {
	st := loadStatus()
	report := preflightReport{UpdatedAt: time.Now().Format(time.RFC3339), Gateway: st.Gateway, Label: st.Label, Consistency: "unknown"}
	add := func(name, state, detail string) {
		report.Checks = append(report.Checks, preflightCheck{name, state, detail})
	}
	settings := loadRuleSettings()
	var parsed meshrule.Settings
	raw, readErr := os.ReadFile(rulesPath())
	validSettings := readErr == nil && json.Unmarshal(raw, &parsed) == nil && meshrule.ValidateApplications(parsed.Applications) == nil
	protection := a.ApplicationProtectionStatus()
	confirmed := validSettings && protectionConfirmed(settings, protection)
	if confirmed {
		add("应用保护", "observed", "后台已报告当前路径的阻断规则安装成功；仍需断线实测")
	} else {
		add("应用保护", "unknown", "保护未确认、配置不一致或后台状态过期，请先保存并等待生效")
	}
	dns := a.DNSProtectionDiagnostics()
	dnsConfirmed := validSettings && dnsProtectionEnabled(settings) && freshStatus(protection.UpdatedAt) && protection.Error == "" && protection.DNSManaged
	dnsOK := dnsConfirmed && dns.ProbeOK && dns.Error == ""
	active := 0
	for _, adapter := range dns.Adapters {
		if adapter.Active && !adapter.SkipManage {
			active++
			if !meshdnsLocalAt(adapter.Servers, adapter.DHCP, dns.Status.DNSServer) {
				dnsOK = false
			}
		}
	}
	if active == 0 {
		dnsOK = false
	}
	if dnsOK {
		add("系统 DNS", "observed", "活动 IPv4 网卡指向 XT，本地 UDP/TCP 上游响应通过；递归 DNS 路径仍需端到端抓包验证")
	} else {
		add("系统 DNS", "unknown", "DNS 接管未确认；"+dns.Error)
	}
	policiesOK := dnsConfirmed && len(dns.Policies) == len(meshdns.BrowserPolicies()) && dns.Error == ""
	for _, p := range dns.Policies {
		if !p.Applied {
			policiesOK = false
		}
	}
	if policiesOK {
		add("浏览器 DNS / WebRTC 策略", "observed", "注册表目标值已写入；需重启并在浏览器策略页核对实际生效，组织云策略可能覆盖")
	} else {
		add("浏览器 DNS / WebRTC 策略", "unknown", "策略未全部写入、存在冲突或保护尚未确认")
	}
	if protection.BrowserUDPBlocked && freshStatus(protection.UpdatedAt) {
		add("浏览器 UDP 阻断", "observed", "Windows 已为检测到的 Chrome、Edge 和 Firefox 安装 UDP 阻断，保留本机和受管 ZeroTier 路径")
	}
	var paths []string
	browserCount := 0
	for _, p := range settings.Applications {
		for _, path := range p.Paths {
			paths = append(paths, path)
			if browserName(path) != "" {
				browserCount++
			}
		}
	}
	if browserCount == 0 {
		add("浏览器登录保护", "attention", "尚未配置 Chrome、Edge 或 Firefox 的实际路径，浏览器登录不能确认为受保护")
	} else {
		add("浏览器登录保护", "observed", fmt.Sprintf("已配置 %d 个受支持浏览器路径；保护覆盖该浏览器全部连接，请检查扩展和本地代理", browserCount))
	}
	processes, err := runningProcesses()
	if err != nil {
		add("运行中子进程", "unknown", "无法枚举进程："+err.Error())
	} else {
		report.Processes = meshpreflight.Coverage(processes, paths)
		state, detail := "unknown", "未发现已配置程序的运行实例；请启动程序后重测，不保证未来子进程自动受保护"
		if len(report.Processes) > 0 {
			state, detail = "observed", "当前可读取的应用及子进程路径已配置；仅为本次快照，不代表网络阻断已实测"
			for _, p := range report.Processes {
				if !p.Covered {
					state, detail = "attention", "发现未覆盖或路径不可读的子进程，详见路径列表"
				}
			}
		}
		add("运行中子进程", state, detail)
	}
	add("IPv6 / WebRTC 实际泄漏", "unknown", "所选程序的 IPv6 外连设为阻断；请打开受保护浏览器检查，STUN 超时不能算通过")
	add("断线保护实测", "unknown", "需在 Windows 上测试出口掉线、内核/后台退出、重启和网卡切换，并对物理网卡抓包")
	if st.Mode == "clash" || !st.Active || !freshStatus(st.UpdatedAt) || (len(settings.Applications) > 0 && !confirmed) {
		add("Anthropic 出口检测", "unknown", "出口未就绪或已配置的应用保护尚未确认，未发起请求；不会回退本地网络检测")
	} else if idx := ifIndexFor(st.Gateway); idx == 0 {
		add("Anthropic 出口检测", "unknown", "找不到所选出口的 ZeroTier 网卡，未发起请求")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		client := exitClient(idx, st)
		report.Traces = meshpreflight.Run(ctx, client)
		client.CloseIdleConnections()
		cancel()
		after := loadStatus()
		if !after.Active || after.Gateway != st.Gateway || after.RegionalDNSAddress != st.RegionalDNSAddress || after.RegionalDNSPort != st.RegionalDNSPort || after.NetworkID != st.NetworkID || after.Since != st.Since || !freshStatus(after.UpdatedAt) || (len(settings.Applications) > 0 && !protectionConfirmed(loadRuleSettings(), a.ApplicationProtectionStatus())) {
			for i := range report.Traces {
				report.Traces[i].State = "unknown"
				report.Traces[i].IP = ""
				report.Traces[i].Country = ""
				report.Traces[i].Warp = ""
				report.Traces[i].Detail = "检测期间出口或保护发生变化，结果已作废"
			}
		}
		report.Consistency = meshpreflight.Consistency(report.Traces)
		state := "unknown"
		if report.Consistency == "same" {
			state = "observed"
		} else if report.Consistency == "different" {
			state = "attention"
		}
		add("Anthropic 出口检测", state, "检测请求与 DNS 显式绑定所选 ZeroTier 出口；不使用环境代理、不回退直连。各域名结果见下方，不能替代应用实际请求验证")
	}
	a.mu.Lock()
	if s := a.browserCheck; s != nil && confirmed && st.Active && s.Context == browserContext(st, settings) {
		report.Browser = s.Report()
		report.BrowserPath = s.BrowserPath
	}
	a.mu.Unlock()
	return report
}

// Small adapters keep DNS policy details in their owning package.
func meshdnsLocalAt(servers []string, dhcp bool, target string) bool {
	return target != "" && len(servers) == 1 && servers[0] == target && !dhcp
}
func meshdnsLocal(servers []string, dhcp bool) bool {
	return len(servers) == 1 && servers[0] == "127.0.0.1" && !dhcp
}

func browserName(path string) string {
	switch strings.ToLower(filepath.Base(path)) {
	case "chrome.exe":
		return "Chrome"
	case "msedge.exe":
		return "Edge"
	case "firefox.exe":
		return "Firefox"
	}
	return ""
}

type browserCandidate struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (a *App) BrowserCandidates() []browserCandidate {
	var paths []string
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if root == "" {
			continue
		}
		for _, sub := range []string{`Google\Chrome\Application\chrome.exe`, `Microsoft\Edge\Application\msedge.exe`, `Mozilla Firefox\firefox.exe`} {
			paths = append(paths, filepath.Join(root, sub))
		}
	}
	for _, p := range loadRuleSettings().Applications {
		paths = append(paths, p.Paths...)
	}
	processes, _ := runningProcesses()
	for _, process := range processes {
		if browserName(process.Path) != "" {
			paths = append(paths, process.Path)
		}
	}
	seen := map[string]bool{}
	var result []browserCandidate
	for _, path := range paths {
		if browserName(path) == "" {
			continue
		}
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		info, err := os.Stat(canonical)
		if err != nil || info.IsDir() || seen[strings.ToLower(canonical)] {
			continue
		}
		seen[strings.ToLower(canonical)] = true
		result = append(result, browserCandidate{Name: browserName(path), Path: canonical})
	}
	return result
}

func (a *App) PickApplicationExecutable() string {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择实际联网的程序", Filters: []runtime.FileFilter{{DisplayName: "Windows 程序 (*.exe)", Pattern: "*.exe"}}})
	if err != nil {
		return ""
	}
	return path
}

func (a *App) OpenBrowserPreflight(path string) string {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil || browserName(canonical) == "" {
		return "请选择已加入保护的 Chrome、Edge 或 Firefox 程序路径"
	}
	settings, st := loadRuleSettings(), loadStatus()
	protection := a.ApplicationProtectionStatus()
	if !st.Active || !freshStatus(st.UpdatedAt) || !protection.DNSReady || !protectionConfirmed(settings, protection) {
		return "请先选择出口并确认应用保护和 DNS 已就绪，再启动浏览器检查"
	}
	found := false
	for _, p := range settings.Applications {
		for _, configured := range p.Paths {
			if strings.EqualFold(configured, canonical) {
				found = true
			}
		}
	}
	if !found {
		return "该浏览器尚未加入应用保护，请先添加路径并保存"
	}
	// Do not claim a helper or embedded WebView is the user's browser.
	s, err := meshbrowsercheck.Start(canonical, st.Gateway, "")
	if err != nil {
		return "无法启动本地检查页：" + err.Error()
	}
	s.Context = browserContext(st, settings)
	command := exec.Command(canonical, s.URL)
	if err = command.Start(); err != nil {
		s.Close()
		return "启动浏览器失败：" + err.Error()
	}
	go command.Wait()
	a.mu.Lock()
	old := a.browserCheck
	a.browserCheck = s
	a.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return ""
}

func (a *App) OpenEnvironmentSettings(section string) string {
	uri := ""
	switch section {
	case "time":
		uri = "ms-settings:dateandtime"
	case "language":
		uri = "ms-settings:regionlanguage"
	default:
		return "未知的设置页面"
	}
	command := exec.Command("explorer.exe", uri)
	if err := command.Start(); err != nil {
		return err.Error()
	}
	go command.Wait()
	return ""
}

func runningProcesses() ([]meshpreflight.Process, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	if err = windows.Process32First(snapshot, &entry); err != nil {
		return nil, err
	}
	var result []meshpreflight.Process
	for {
		p := meshpreflight.Process{PID: entry.ProcessID, Parent: entry.ParentProcessID, Name: windows.UTF16ToString(entry.ExeFile[:])}
		if handle, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID); e == nil {
			buffer := make([]uint16, 32768)
			size := uint32(len(buffer))
			if windows.QueryFullProcessImageName(handle, 0, &buffer[0], &size) == nil {
				p.Path = windows.UTF16ToString(buffer[:size])
			}
			windows.CloseHandle(handle)
		}
		result = append(result, p)
		err = windows.Process32Next(snapshot, &entry)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
