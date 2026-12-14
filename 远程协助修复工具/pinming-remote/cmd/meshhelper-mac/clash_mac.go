package main

import (
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/meshmac"
)

const (
	clashTunDetail   = "Clash Verge 已连接，组网助手已关闭；Clash 断开后会自动恢复所选出口"
	clashProxyDetail = "Clash Verge 的系统代理已连接，组网助手已关闭；Clash 断开后会自动恢复所选出口"
	clashRouteDetail = "Clash Verge 正在接管网络，组网助手已关闭；Clash 断开后会自动恢复所选出口"
)

type clashFacts struct {
	Core, TunKnown, Tun, Proxy, ForeignTun bool
}

// decideClashStandDown 只在 Clash Verge 自己处于连接状态时让路。进程在、但 TUN 和系统代理都没开，不算在线。
func decideClashStandDown(f clashFacts) (bool, string) {
	if !f.Core {
		return false, ""
	}
	if f.TunKnown && f.Tun {
		return true, clashTunDetail
	}
	if f.Proxy {
		return true, clashProxyDetail
	}
	if !f.TunKnown && f.ForeignTun {
		return true, clashRouteDetail
	}
	return false, ""
}

var clashHomes = defaultClashHomes

func defaultClashHomes() []string {
	var owner struct {
		UID int `json:"uid"`
	}
	if readJSON(filepath.Join(home, "owner.json"), &owner) != nil || owner.UID < 501 {
		return nil
	}
	account, err := user.LookupId(strconv.Itoa(owner.UID))
	if err != nil || account.HomeDir == "" || account.HomeDir == "/" {
		return nil
	}
	return []string{account.HomeDir}
}

func clashStandDown() (bool, string) {
	text, err := command(4*time.Second, "/bin/ps", "-axww", "-o", "command=")
	if err != nil {
		return false, ""
	}
	cores := clashCoresFromPS(text)
	if len(cores) == 0 {
		return false, ""
	}
	known, on, port := loadClashRuntime(cores)
	if known && on {
		return true, clashTunDetail
	}
	foreign := false
	if routeOut, e := command(4*time.Second, "/sbin/route", "-n", "get", "1.1.1.1"); e == nil {
		iface := meshmac.ParseRoute(routeOut).Interface
		foreign = strings.HasPrefix(iface, "utun") && iface != meshmac.Tunnel
	}
	proxy := port > 0 && systemProxyUses(port)
	return decideClashStandDown(clashFacts{Core: true, TunKnown: known, Tun: on, Proxy: proxy, ForeignTun: foreign})
}

type clashProc struct {
	Line, File, Dir string
}

func clashCoresFromPS(text string) []clashProc {
	var cores []clashProc
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !lineIsVergeCore(line) {
			continue
		}
		cores = append(cores, clashProc{Line: line, File: extractFlag(line, "f"), Dir: extractFlag(line, "d")})
	}
	return cores
}

// lineIsVergeCore 按整行识别。ps 不会给带空格的程序路径加引号，不能先按空格拆开再看 argv0。
func lineIsVergeCore(line string) bool {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "xtmeshmac") || strings.Contains(lower, "xtmeshhelper") {
		return false
	}
	if strings.Contains(lower, "/verge-mihomo") || strings.HasSuffix(lower, "verge-mihomo") {
		return true
	}
	if strings.Contains(lower, "/clash-verge-service") || strings.HasSuffix(lower, "/clash-verge") {
		return true
	}
	return strings.Contains(lower, "clash-verge") && (strings.Contains(lower, "/mihomo") || strings.Contains(lower, "/clash-meta"))
}

func extractFlag(line, name string) string {
	for _, prefix := range []string{"--" + name + "=", "-" + name + "=", "--" + name + " ", "-" + name + " "} {
		i := strings.Index(line, prefix)
		if i < 0 {
			continue
		}
		rest := strings.TrimSpace(line[i+len(prefix):])
		if rest == "" {
			continue
		}
		if rest[0] == '"' || rest[0] == '\'' {
			if end := strings.IndexByte(rest[1:], rest[0]); end >= 0 {
				return rest[1 : 1+end]
			}
		}
		return strings.Fields(rest)[0]
	}
	return ""
}

type clashRuntime struct {
	HasTun bool
	Tun    bool
	Port   int
}

func parseClashRuntime(raw []byte) clashRuntime {
	var st clashRuntime
	tunIndent := -1
	for _, line := range strings.Split(string(raw), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		key, val, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if indent == 0 {
			tunIndent = -1
			switch key {
			case "tun":
				tunIndent = 0
			case "mixed-port":
				if n := parsePort(val); n > 0 {
					st.Port = n
				}
			case "port":
				if st.Port == 0 {
					st.Port = parsePort(val)
				}
			case "enable_tun_mode":
				if !st.HasTun {
					if on, ok := yamlBool(val); ok {
						st.HasTun, st.Tun = true, on
					}
				}
			}
			continue
		}
		if tunIndent >= 0 && indent > tunIndent && key == "enable" {
			if on, ok := yamlBool(val); ok {
				st.HasTun, st.Tun = true, on
			}
		}
	}
	return st
}

func yamlBool(v string) (bool, bool) {
	switch strings.ToLower(v) {
	case "true", "yes", "on":
		return true, true
	case "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func parsePort(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

func loadClashRuntime(cores []clashProc) (known, on bool, port int) {
	var paths []string
	for _, proc := range cores {
		if proc.File != "" {
			paths = append(paths, proc.File)
		}
		if proc.Dir != "" {
			paths = append(paths, filepath.Join(proc.Dir, "config.yaml"), filepath.Join(proc.Dir, "clash-verge.yaml"))
		}
	}
	for _, dir := range clashHomes() {
		for _, rel := range []string{
			"Library/Application Support/io.github.clash-verge-rev.clash-verge-rev",
			"Library/Application Support/clash-verge",
			"Library/Application Support/io.github.clash-verge.clash-verge",
		} {
			base := filepath.Join(dir, rel)
			paths = append(paths, filepath.Join(base, "clash-verge.yaml"), filepath.Join(base, "config.yaml"), filepath.Join(base, "verge.yaml"))
		}
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) > 8<<20 {
			continue
		}
		st := parseClashRuntime(raw)
		if st.Port > 0 && port == 0 {
			port = st.Port
		}
		if st.HasTun && !known {
			known, on = true, st.Tun
		}
		if known && port > 0 {
			return
		}
	}
	return
}

func systemProxyUses(port int) bool {
	out, err := command(6*time.Second, "/usr/sbin/networksetup", "-listallnetworkservices")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "An asterisk") || strings.HasPrefix(line, "*") {
			continue
		}
		proxy, e := command(6*time.Second, "/usr/sbin/networksetup", "-getwebproxy", line)
		if e == nil && proxyPointsAt(proxy, port) {
			return true
		}
	}
	return false
}

func proxyPointsAt(out string, port int) bool {
	enabled := false
	server := ""
	got := 0
	for _, line := range strings.Split(out, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "enabled":
			enabled = strings.EqualFold(val, "yes")
		case "server":
			server = strings.Trim(val, "()")
		case "port":
			got, _ = strconv.Atoi(val)
		}
	}
	return enabled && got == port && (server == "127.0.0.1" || strings.EqualFold(server, "localhost") || server == "::1")
}
