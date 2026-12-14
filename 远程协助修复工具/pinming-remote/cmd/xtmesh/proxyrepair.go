package main

// 旧终端可能仍指定已经关闭的 Clash 端口。用独立、仅本机的内核入口兼容这些进程，
// 出站固定绑定当前 XTMesh 出口；不修改进程环境，不重启 Claude，不启用第二个 TUN。
import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/meshagent"
)

const legacyAddr = "127.0.0.1:7890"
const legacyController = "127.0.0.1:19191"

func legacyFlag() string { return filepath.Join(varDir, "legacy-proxy.enabled") }

func legacyConfig(dev, secret string) ([]byte, error) {
	if dev == "" || secret == "" {
		return nil, fmt.Errorf("兼容代理缺少出口网卡或管理密钥")
	}
	return json.MarshalIndent(map[string]any{
		"mixed-port": 7890, "bind-address": "127.0.0.1", "allow-lan": false,
		"mode": "rule", "log-level": "warning", "ipv6": false,
		"find-process-mode": "off", "external-controller": legacyController, "secret": secret,
		"tun": map[string]any{"enable": false},
		"dns": map[string]any{
			"enable": true, "listen": "", "ipv6": false, "enhanced-mode": "redir-host",
			"default-nameserver": []string{"1.1.1.1", "8.8.8.8"},
			"nameserver":         []string{"https://1.1.1.1/dns-query#出口", "https://8.8.8.8/dns-query#出口"},
		},
		"proxies": []map[string]any{{"name": "出口", "type": "direct", "udp": true, "interface-name": dev}},
		"rules":   []string{"MATCH,出口"},
	}, "", "  ")
}

func portOpen(addr string) bool {
	c, err := net.DialTimeout("tcp4", addr, 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (p *linuxPlatform) ensureLegacy(st meshagent.Status) error {
	if !st.Active {
		p.legacy.stopProcess()
		return fmt.Errorf("XTMesh 当前没有可用出口，请先选择出口并点击「立即检查」")
	}
	dev, _, err := ztDevFor(st.Gateway)
	if err != nil {
		p.legacy.stopProcess()
		return err
	}
	if !p.legacy.running() && (portOpen(legacyAddr) || portOpen(legacyController)) {
		return fmt.Errorf("7890 或 19191 端口被其他程序占用，未接管，也未结束任何程序")
	}
	if p.legacy.secret == "" {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		p.legacy.secret = hex.EncodeToString(b)
	}
	cfg, err := legacyConfig(dev, p.legacy.secret)
	if err != nil {
		return err
	}
	if err := p.legacy.start(cfg, filepath.Join(varDir, "legacy-proxy"), legacyController, "本机兼容代理"); err != nil {
		return err
	}
	if !ownsLegacyListener(p.legacy.cmd.Process.Pid) {
		p.legacy.stopProcess()
		return fmt.Errorf("兼容代理未能监听 127.0.0.1:7890，可能存在端口冲突")
	}
	return nil
}

// 内核可能在代理端口绑定失败后继续提供管理接口。验证 socket 属于本次子进程，
// 防止端口竞争时把另一个程序误认为修复成功，同时确认没有绑定到公网地址。
func ownsLegacyListener(pid int) bool {
	return ownsLegacyListenerAt("/proc", pid)
}

func ownsLegacyListenerAt(proc string, pid int) bool {
	base := filepath.Join(proc, strconv.Itoa(pid))
	tcp, err := os.ReadFile(filepath.Join(base, "net", "tcp"))
	if err != nil {
		return false
	}
	inodes := map[string]bool{}
	for _, line := range strings.Split(string(tcp), "\n") {
		f := strings.Fields(line)
		if len(f) > 9 && f[1] == "0100007F:1ED2" && f[3] == "0A" {
			inodes["socket:["+f[9]+"]"] = true
		}
	}
	fds, _ := os.ReadDir(filepath.Join(base, "fd"))
	for _, fd := range fds {
		link, _ := os.Readlink(filepath.Join(base, "fd", fd.Name()))
		if inodes[link] {
			return true
		}
	}
	return false
}

// 请求不带 API 密钥，也不读取响应正文。401/404 只表示 TLS/HTTP 链路通，不表示账号可用。
func apiProbe(proxy bool) (int, time.Duration, error) {
	tr := &http.Transport{Proxy: nil, TLSHandshakeTimeout: 6 * time.Second}
	if proxy {
		u, _ := url.Parse("http://" + legacyAddr)
		tr.Proxy = http.ProxyURL(u)
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.anthropic.com/", nil)
	start := time.Now()
	r, err := client.Do(req)
	d := time.Since(start)
	if err != nil {
		return 0, d, err
	}
	r.Body.Close()
	return r.StatusCode, d, nil
}

func probeText(proxy bool) (string, bool) {
	code, d, err := apiProbe(proxy)
	if err != nil {
		// 不输出可能带凭据的环境或服务响应。
		return fmt.Sprintf("连接失败（%d ms），请检查出口、DNS 和本机代理端口", d.Milliseconds()), false
	}
	text := fmt.Sprintf("TLS/HTTP 已连接，HTTP %d，%d ms", code, d.Milliseconds())
	if code == 403 || code == 407 || code == 429 || code >= 500 {
		return text + "；服务拒绝、限流或异常，不能据此认定 Claude 可用", false
	}
	return text + "（未验证账号、地区资格或模型调用）", true
}

type claudeProxy struct {
	PID    string
	Vars   []string
	Legacy bool
}

func isClaudeProcess(comm, exe string, argv []string) bool {
	if strings.TrimSpace(comm) == "claude" || filepath.Base(exe) == "claude" {
		return true
	}
	// npm 版本是 node 进程；只检查启动脚本，不搜索用户提示词。
	if len(argv) > 1 && (filepath.Base(argv[0]) == "node" || filepath.Base(argv[0]) == "nodejs") {
		s := filepath.ToSlash(argv[1])
		return filepath.Base(s) == "claude" || strings.HasSuffix(s, "/@anthropic-ai/claude-code/cli.js")
	}
	return false
}

func proxyEnv(env []byte) ([]string, bool) {
	var vars []string
	legacy := false
	for _, v := range strings.Split(string(env), "\x00") {
		key, value, ok := strings.Cut(v, "=")
		if !ok || value == "" {
			continue
		}
		if key != "HTTP_PROXY" && key != "HTTPS_PROXY" && key != "ALL_PROXY" && key != "http_proxy" && key != "https_proxy" && key != "all_proxy" {
			continue
		}
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" {
			vars = append(vars, key+"=已设置（格式无法识别）")
			continue
		}
		// 只显示协议、主机和端口，用户名、密码、路径及查询全部丢弃。
		vars = append(vars, key+"="+u.Scheme+"://"+u.Host)
		host := strings.ToLower(u.Hostname())
		if u.Port() == "7890" && (host == "127.0.0.1" || host == "localhost") && (u.Scheme == "http" || u.Scheme == "socks5" || u.Scheme == "socks5h") && u.User == nil {
			legacy = true
		}
	}
	sort.Strings(vars)
	return vars, legacy
}

func scanClaude(proc string) ([]claudeProxy, int) {
	entries, _ := os.ReadDir(proc)
	var found []claudeProxy
	unreadable := 0
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil || !e.IsDir() {
			continue
		}
		base := filepath.Join(proc, e.Name())
		comm, _ := os.ReadFile(filepath.Join(base, "comm"))
		exe, _ := os.Readlink(filepath.Join(base, "exe"))
		args, _ := os.ReadFile(filepath.Join(base, "cmdline"))
		if !isClaudeProcess(string(comm), exe, strings.Split(string(args), "\x00")) {
			continue
		}
		env, err := os.ReadFile(filepath.Join(base, "environ"))
		if err != nil {
			unreadable++
			continue
		}
		vars, legacy := proxyEnv(env)
		found = append(found, claudeProxy{PID: e.Name(), Vars: vars, Legacy: legacy})
	}
	return found, unreadable
}

func (p *linuxPlatform) proxyDiagnosis() (string, error) {
	st := loadStatus()
	var b strings.Builder
	fmt.Fprintf(&b, "XTMesh %s\n当前出口：%s，模式：%s，已启用：%t\n", AppVersion, st.Label, st.Mode, st.Active)
	if st.Error != "" {
		fmt.Fprintln(&b, "出口提示："+st.Error)
	}
	if st.Active {
		dev, _, err := ztDevFor(st.Gateway)
		if err != nil {
			fmt.Fprintln(&b, "出口网卡异常："+err.Error())
		} else {
			fmt.Fprintln(&b, "出口网卡："+dev)
		}
	}
	if i, err := net.InterfaceByName("XTMesh"); err == nil {
		fmt.Fprintf(&b, "TUN 网卡：XTMesh，UP=%t\n", i.Flags&net.FlagUp != 0)
	}
	fmt.Fprintf(&b, "127.0.0.1:7890 正在监听：%t；由 XTMesh 兼容代理管理：%t\n", portOpen(legacyAddr), p.legacy.running())
	fmt.Fprintf(&b, "兼容代理自动恢复已启用：%t\n", p.legacyEnabled)
	if p.legacyError != "" {
		fmt.Fprintln(&b, "兼容代理提示："+p.legacyError)
	}
	processes, unreadable := scanClaude("/proc")
	legacy := false
	for i, proc := range processes {
		if i >= 20 {
			fmt.Fprintln(&b, "其余 Claude 进程省略")
			break
		}
		fmt.Fprintf(&b, "\nClaude PID %s：\n", proc.PID)
		if len(proc.Vars) == 0 {
			fmt.Fprintln(&b, "  未设置代理环境变量；请检查 Claude 自身或启动器配置")
		}
		for _, v := range proc.Vars {
			fmt.Fprintln(&b, "  "+v)
		}
		legacy = legacy || proc.Legacy
	}
	if len(processes) == 0 {
		fmt.Fprintln(&b, "未发现可读取环境的 Claude 进程；容器、其他主机或启动器内的配置无法据此排除")
	}
	if unreadable > 0 {
		fmt.Fprintf(&b, "%d 个 Claude 进程环境无法读取\n", unreadable)
	}
	direct, _ := probeText(false)
	fmt.Fprintln(&b, "\n不使用环境代理访问 Anthropic："+direct)
	if portOpen(legacyAddr) {
		proxy, _ := probeText(true)
		fmt.Fprintln(&b, "经 127.0.0.1:7890 访问 Anthropic："+proxy)
	}
	if legacy {
		fmt.Fprintln(&b, "\n检测到 Claude 仍使用旧本机代理。可点击「自动修复」，为该地址提供 XTMesh 兼容入口，保留 Claude 会话。")
	} else {
		fmt.Fprintln(&b, "\n自动修复仅处理本机 7890 旧代理，不会修改账号、密钥、Claude 配置或其他代理地址。")
	}
	return b.String(), nil
}

func (p *linuxPlatform) repairProxy() (string, error) {
	st := loadStatus()
	if err := p.ensureLegacy(st); err != nil {
		return "未修改 Claude 进程或环境变量。", err
	}
	probe, ok := probeText(true)
	if !ok {
		if !p.legacyEnabled {
			p.legacy.stopProcess()
		}
		return probe, fmt.Errorf("代理连通性验证未通过，不能报告修复成功")
	}
	if err := os.WriteFile(legacyFlag(), []byte("enabled\n"), 0600); err != nil {
		if !p.legacyEnabled {
			p.legacy.stopProcess()
		}
		return "", fmt.Errorf("保存兼容代理设置失败：%w", err)
	}
	p.legacyEnabled = true
	return "已启用本机兼容代理 127.0.0.1:7890，出站和 DNS 经当前 XTMesh 出口「" + st.Label + "」。\n" + probe + "\n仍使用该地址的 Claude 可直接重试，原会话保留。\n兼容代理随 XTMesh 启动并跟随出口；取消出口时停止。使用该端口的其他本机程序也会经此出口。\n如需撤销，点击「关闭兼容代理」。无需执行 clashctl on。", nil
}

func (p *linuxPlatform) disableLegacy() (string, error) {
	if err := os.Remove(legacyFlag()); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	p.legacyEnabled = false
	p.legacy.stopProcess()
	return "已关闭 XTMesh 本机兼容代理。仍指向 127.0.0.1:7890 的程序需要清除代理后重新启动；其他程序占用的端口未处理。", nil
}
