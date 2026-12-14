// Package meshmac contains macOS configuration and recovery logic that can be
// tested on the build server without changing its network.
package meshmac

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"

	"pinming-remote/internal/meshrule"
)

const Tunnel = "utun98"

type Route struct{ Gateway, Interface string }

func ParseRoute(s string) Route {
	var r Route
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		switch k {
		case "gateway":
			r.Gateway = strings.TrimSpace(v)
		case "interface":
			r.Interface = strings.TrimSpace(v)
		}
	}
	return r
}

var serviceLine = regexp.MustCompile(`^\([0-9]+\) (.+)$`)
var deviceLine = regexp.MustCompile(`Device:\s*([^,)]+)`)

func ServiceForDevice(s, device string) string {
	name := ""
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if m := serviceLine.FindStringSubmatch(line); m != nil {
			name = m[1]
		}
		if m := deviceLine.FindStringSubmatch(line); m != nil && m[1] == device {
			return name
		}
	}
	return ""
}

// Empty means DHCP/automatic; do not restore the explanatory text as an IP.
func ParseDNS(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if ip := net.ParseIP(strings.TrimSpace(line)); ip != nil {
			out = append(out, ip.String())
		}
	}
	return out
}

func ValidInterface(s string) bool {
	return regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,31}$`).MatchString(s)
}

type Options struct {
	Settings                                           meshrule.Settings
	ExitInterface, DirectInterface, Controller, Secret string
	Exclude, PanelIPs                                  []string
}

func Config(o Options) ([]byte, error) {
	if !ValidInterface(o.ExitInterface) || !ValidInterface(o.DirectInterface) || o.ExitInterface == o.DirectInterface {
		return nil, fmt.Errorf("出口网卡和本机直连网卡不正确")
	}
	st := o.Settings
	global := st.Mode == meshrule.ModeGlobal
	if global {
		st.Mode = meshrule.ModeSmart
	}
	if st.Mode != meshrule.ModeSmart && st.Mode != meshrule.ModeList {
		return nil, fmt.Errorf("分流方式不正确")
	}
	raw, err := meshrule.Config(meshrule.Options{Settings: st, ExitIface: o.ExitInterface,
		Exclude: o.Exclude, SelfIPs: o.PanelIPs, SelfDomain: "zero.kj1001.top",
		Controller: o.Controller, Secret: o.Secret, Stack: "gvisor",
		RuleBase: "https://zero.kj1001.top/downloads/mesh-rules"})
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	cfg["interface-name"] = o.DirectInterface
	cfg["find-process-mode"] = "off"
	tun := cfg["tun"].(map[string]any)
	tun["device"], tun["mtu"] = Tunnel, 1400
	tun["auto-detect-interface"] = false
	tun["dns-hijack"] = []string{"any:53", "tcp://any:53"}
	dns := cfg["dns"].(map[string]any)
	// macOS cannot hijack queries sent to a LAN DNS. The daemon temporarily
	// points only the active network service at this loopback listener.
	dns["listen"] = "127.0.0.1:53"
	exitDNS := []string{"https://1.1.1.1/dns-query#" + meshrule.ExitProxy, "https://8.8.8.8/dns-query#" + meshrule.ExitProxy}
	switch {
	case global:
		delete(cfg, "rule-providers")
		cfg["rules"] = []string{"DOMAIN-SUFFIX,zero.kj1001.top,DIRECT", "GEOIP,LAN,DIRECT", "MATCH," + meshrule.ExitProxy}
		dns["nameserver"] = exitDNS
		dns["nameserver-policy"] = map[string]any{"+.zero.kj1001.top": domesticDNS}
	case st.Mode == meshrule.ModeSmart:
		// 默认经出口加密解析，只有命中直连规则的国内域名才交给国内 DNS。
		// 通用配置默认用国内 DNS、仅国外列表走出口，未收录的国外域名会从本机直接
		// 查询国内递归服务器，被泄漏检测判定为暴露所在地。
		dns["nameserver"] = exitDNS
		dns["nameserver-policy"] = smartDNSPolicy(dns["nameserver-policy"])
	}
	return json.MarshalIndent(cfg, "", "  ")
}

var domesticDNS = []string{"223.5.5.5", "119.29.29.29"}

// smartDNSPolicy 智能分流的解析策略：直连规则集与国内域名走国内 DNS，
// 保留通用配置中用户指定域名与云厂商内网域名的条目，其余域名落到默认出口解析。
func smartDNSPolicy(existing any) map[string]any {
	policy := map[string]any{"+.zero.kj1001.top": domesticDNS}
	for _, rs := range meshrule.RuleSets {
		if rs.Target == "DIRECT" && rs.Behavior == "domain" {
			policy["rule-set:"+rs.Name] = domesticDNS
		}
	}
	policy["geosite:cn"] = domesticDNS
	policy["geosite:private"] = domesticDNS
	if prev, ok := existing.(map[string]any); ok {
		for k, v := range prev {
			if k == "geosite:geolocation-!cn" {
				continue
			}
			policy[k] = v
		}
	}
	return policy
}

// Restore only our exact override. A user changing DNS while connected keeps
// their new choice; recovery must not overwrite it.
func OwnsDNS(current []string) bool { return len(current) == 1 && current[0] == "127.0.0.1" }
