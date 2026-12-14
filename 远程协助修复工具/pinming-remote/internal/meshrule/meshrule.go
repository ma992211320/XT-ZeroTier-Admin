// Package meshrule 生成 XT组网助手「智能分流」用的 mihomo 内核配置。
//
// 内核开虚拟网卡（TUN）接管本机流量，按规则决定走哪条路：
//   - 出口：mihomo 的 direct 出站绑定到 ZeroTier 网卡，经同网络的出口设备上网；
//   - 直连：照常走本机网络。
//
// 两种模式：
//   - smart 智能分流：规则与 Clash Verge 常用的 Loyalsoldier/clash-rules「白名单模式」相同
//     （国内、苹果、内网等直连，Google、Telegram 和 proxy 列表及其余走出口），
//     用户列出的网站额外强制走出口；规则集和地理数据每天从本站镜像自动更新；
//   - list  指定网站：只有用户列出的域名 / IP 段走出口，其余直连。
//
// 输出 JSON（YAML 的子集，mihomo 直接能读），本包不碰系统，可在 Linux 上测试。
package meshrule

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"pinming-remote/internal/meshtunaddr"
	"regexp"
	"sort"
	"strings"
)

const (
	ModeGlobal    = "global" // 全局：不用内核，改路由（meshroute）
	ModeSmart     = "smart"
	ModeList      = "list"
	ModeApps      = "apps"
	ModeGlobalDNS = "global-dns" // Windows full exit through core plus owned DNS

	ExitProxy = "出口"
	maxItems  = 500
)

// Settings 用户在窗口里选的分流方式，存在本机 rules.json。
type Settings struct {
	DisableClashCoordination bool                `json:"disableClashCoordination,omitempty"`
	DNSProtection            bool                `json:"dnsProtection,omitempty"`
	FollowExitTimeZone       bool                `json:"followExitTimeZone,omitempty"`
	FollowExitLanguage       bool                `json:"followExitLanguage,omitempty"`
	FollowBrowserLanguage    string              `json:"followBrowserLanguage,omitempty"`
	Mode                     string              `json:"mode"`
	Items                    []string            `json:"items"` // 指定网站模式：每行一个域名或 IP 段
	Applications             []ApplicationPolicy `json:"applications,omitempty"`
	AppPreviousMode          string              `json:"appPreviousMode,omitempty"`
}

// ZeroTierDNS is one explicitly enabled managed DNS suffix and its local adapter.
type ZeroTierDNS struct {
	Domain    string
	Interface string
	Servers   []netip.Addr
}

// Options 生成配置所需的本机情况。
type Options struct {
	FakeIPRange        string // Windows: selected reserved pool also determines TUN IPv4
	DisableDNSListener bool   // Windows TUN supplies DNS internally; no OS port 53 bind
	WindowsDNS         bool   // Windows local port 53 plus journaled adapter DNS takeover
	WindowsIPv6Guard   bool   // XT owns WFP IPv6 filtering for this protected core session
	ZeroTierDNS        []ZeroTierDNS
	RegionalDNS        netip.AddrPort // TCP inside the selected ZeroTier exit tunnel
	Settings
	ExitIface  string   // 出口所在的本机 ZeroTier 网卡名，如 "ZeroTier One [aabbccdd02d2e5cc]"
	Exclude    []string // 不进虚拟网卡的网段：ZeroTier 网段、内网
	Controller string   // 内核管理接口，如 127.0.0.1:19190
	Secret     string
	SelfDomain string   // 本站域名，永远直连
	SelfIPs    []string // 本站真实 IPv4：不进虚拟网卡，内核重启时助手和网站的连接不断
	// TransportIPs is a stable per-core-session seed of ZeroTier physical
	// endpoints. Exclude these before the TUN is created; dynamic endpoints are
	// maintained by the Windows transport route manager without restarting TUN.
	TransportIPs []string
	// ExcludeUIDs Linux：这些用户的流量不进虚拟网卡（如 zerotier-one 运行用户，免得隧道绕进自己）
	ExcludeUIDs []int
	// Stack 虚拟网卡协议栈，默认 mixed。Linux 服务器用 gvisor：mixed 的 TCP 走系统协议栈，
	// 会被宝塔 / ufw / firewalld 默认拒绝入站的防火墙拦掉（DNS 通、TCP 全超时）。
	Stack string
	// SystemDNS 本机原来的 DNS（云服务器的内网 DNS）。云厂商内网域名（如腾讯云对时 ntpupdate.tencentyun.com）
	// 只有它能解析，这些域名交给它查、也不发假 IP。
	SystemDNS []string
	RuleBase  string // 规则镜像地址，如 https://zero.kj1001.top/downloads/mesh-rules
}

// cloudInternal 云厂商内网域名：公共 DNS 查不到，交给本机原来的 DNS。
var cloudInternal = []string{"+.tencentyun.com", "+.tencentyun.cn", "+.aliyuncs.com", "+.myhuaweicloud.com", "+.internal"}

//go:embed domestic-direct.txt
var domesticDirectList string

var domesticDirectDomains = strings.Fields(domesticDirectList)

// RuleSets 智能分流用到的规则集（与 Loyalsoldier/clash-rules 同名同格式），按匹配顺序排列。
// 本站 scripts/update-mesh-rules.sh 每天镜像这些文件，安装包里也带一份首次使用。
var RuleSets = []struct{ Name, Behavior, Target string }{
	{"applications", "classical", "DIRECT"},
	{"private", "domain", "DIRECT"},
	{"icloud", "domain", "DIRECT"},
	{"apple", "domain", "DIRECT"},
	{"google", "domain", ExitProxy},
	{"proxy", "domain", ExitProxy},
	{"direct", "domain", "DIRECT"},
	{"lancidr", "ipcidr", "DIRECT"},
	{"cncidr", "ipcidr", "DIRECT"},
	{"telegramcidr", "ipcidr", ExitProxy},
}

const ruleUpdateSeconds = 86400

var rxDomain = regexp.MustCompile(`^(\*\.|\+\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62}$`)

// ParseItems 把用户输入（逐行，允许带 http:// 和路径）整理成域名和 IP 段，返回无法识别的行。
func ParseItems(lines []string) (domains, cidrs, bad []string) {
	seen := map[string]bool{}
	for _, raw := range lines {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if i := strings.Index(s, "://"); i >= 0 {
			s = s[i+3:]
		}
		if i := strings.IndexAny(s, "/?#"); i >= 0 && !isCIDRish(s) {
			s = s[:i]
		}
		if h, _, err := net.SplitHostPort(s); err == nil {
			s = h
		}
		switch {
		case seen[s]:
		case net.ParseIP(s) != nil && net.ParseIP(s).To4() != nil:
			cidrs, seen[s] = append(cidrs, s+"/32"), true
		case isCIDRish(s):
			if _, n, err := net.ParseCIDR(s); err == nil && n.IP.To4() != nil {
				cidrs, seen[s] = append(cidrs, n.String()), true
			} else {
				bad = append(bad, strings.TrimSpace(raw))
			}
		case rxDomain.MatchString(s):
			domains, seen[s] = append(domains, strings.TrimPrefix(strings.TrimPrefix(s, "*."), "+.")), true
		default:
			bad = append(bad, strings.TrimSpace(raw))
		}
	}
	return domains, cidrs, bad
}

func isCIDRish(s string) bool {
	return strings.Count(s, "/") == 1 && net.ParseIP(s[:strings.Index(s, "/")]) != nil
}

// Config 生成 mihomo 配置。
func Config(o Options) ([]byte, error) {
	if o.Mode != ModeSmart && o.Mode != ModeList && o.Mode != ModeApps && o.Mode != ModeGlobalDNS {
		return nil, errors.New("全局模式不使用分流内核")
	}
	if strings.TrimSpace(o.ExitIface) == "" {
		return nil, errors.New("找不到出口所在的 ZeroTier 网卡")
	}
	if o.FakeIPRange != "" {
		if err := meshtunaddr.Validate(o.FakeIPRange); err != nil {
			return nil, err
		}
	}
	if err := ValidateApplications(o.Applications); err != nil {
		return nil, err
	}
	domains, cidrs, _ := ParseItems(o.Items)
	if o.Mode == ModeList && len(domains)+len(cidrs) == 0 {
		return nil, errors.New("「指定网站」模式还没填网站")
	}
	if len(domains)+len(cidrs) > maxItems {
		return nil, errors.New("网站列表太长，最多 500 条")
	}

	// 先放永远直连的：ZeroTier 自己、本助手、本站、内网
	rules := []string{
		"PROCESS-NAME,zerotier-one_x64.exe,DIRECT",
		"PROCESS-NAME,zerotier-one_x86.exe,DIRECT",
		"PROCESS-NAME,XTMeshHelper.exe,DIRECT",
		"PROCESS-NAME,zerotier-one,DIRECT",
		"PROCESS-NAME,xtmesh,DIRECT",
		"PROCESS-NAME,verge-mihomo.exe,DIRECT",
		"PROCESS-NAME,clash-verge.exe,DIRECT",
	}
	if len(o.Applications) == 0 {
		rules = append(rules, "DST-PORT,9993,DIRECT")
	}
	if o.SelfDomain != "" {
		rules = append(rules, "DOMAIN-SUFFIX,"+o.SelfDomain+",DIRECT")
	}
	if len(o.Applications) > 0 {
		for _, app := range o.Applications {
			for _, path := range app.Paths {
				rules = append(rules, "PROCESS-PATH,"+path+","+ExitProxy)
			}
			for _, domain := range ApplicationDomains[app.ID] {
				rules = append(rules, "DOMAIN-SUFFIX,"+domain+","+ExitProxy)
			}
		}
	}
	for _, n := range o.Exclude {
		rule := "IP-CIDR,"
		if strings.Contains(n, ":") {
			rule = "IP-CIDR6,"
		}
		rules = append(rules, rule+n+",DIRECT,no-resolve")
	}
	transport := transportPrefixes(o.TransportIPs)
	for _, n := range transport {
		rules = append(rules, "IP-CIDR,"+n+",DIRECT,no-resolve")
	}

	dnsPolicy := map[string][]string{}
	exitDNS := []string{"https://1.1.1.1/dns-query#" + ExitProxy, "https://8.8.8.8/dns-query#" + ExitProxy}
	if o.RegionalDNS.IsValid() {
		if !o.WindowsDNS || !o.RegionalDNS.Addr().Is4() || !o.RegionalDNS.Addr().IsPrivate() || o.RegionalDNS.Port() < 1024 {
			return nil, errors.New("出口递归 DNS 地址无效")
		}
		exitDNS = []string{"tcp://" + o.RegionalDNS.String() + "#" + ExitProxy}
	}
	providers := map[string]any{}
	switch o.Mode {
	case ModeGlobalDNS:
		rules = append(rules, "MATCH,"+ExitProxy)
	case ModeSmart:
		if o.RuleBase == "" {
			return nil, errors.New("缺少规则更新地址")
		}
		// 用户列出的网站优先强制走出口
		for _, d := range domains {
			rules = append(rules, "DOMAIN-SUFFIX,"+d+","+ExitProxy)
		}
		for _, c := range cidrs {
			rules = append(rules, "IP-CIDR,"+c+","+ExitProxy+",no-resolve")
		}
		for _, d := range domesticDirectDomains {
			rules = append(rules, "DOMAIN-SUFFIX,"+d+",DIRECT")
		}
		for _, rs := range RuleSets {
			providers[rs.Name] = map[string]any{
				"type": "http", "behavior": rs.Behavior, "format": "yaml",
				"url":      strings.TrimRight(o.RuleBase, "/") + "/" + rs.Name + ".txt",
				"path":     "./ruleset/" + rs.Name + ".yaml",
				"interval": ruleUpdateSeconds,
				"proxy":    "DIRECT",
			}
			r := "RULE-SET," + rs.Name + "," + rs.Target
			if rs.Behavior == "ipcidr" {
				r += ",no-resolve"
			}
			rules = append(rules, r)
		}
		rules = append(rules, "GEOIP,LAN,DIRECT", "GEOIP,CN,DIRECT", "MATCH,"+ExitProxy)
		// 国外域名经出口查，避免国内 DNS 返回被污染的地址
		dnsPolicy["geosite:geolocation-!cn"] = exitDNS
		for _, d := range domains {
			dnsPolicy["+."+d] = exitDNS
		}
		addDomesticDirectDNS(dnsPolicy)
	case ModeApps:
		if len(o.Applications) == 0 {
			return nil, errors.New("请至少启用一个应用策略")
		}
		if o.WindowsDNS && ProtectsClaude(o.Applications) {
			// Unattributed TUN connections must not bypass the chosen exit.
			rules = append(rules, "PROCESS-PATH-REGEX,.+,DIRECT", "MATCH,"+ExitProxy)
		} else {
			rules = append(rules, "MATCH,DIRECT")
		}
	case ModeList:
		for _, d := range domains {
			rules = append(rules, "DOMAIN-SUFFIX,"+d+","+ExitProxy)
			dnsPolicy["+."+d] = exitDNS
		}
		for _, c := range cidrs {
			rules = append(rules, "IP-CIDR,"+c+","+ExitProxy+",no-resolve")
		}
		rules = append(rules, "MATCH,DIRECT")
	}

	stack := o.Stack
	if stack == "" {
		stack = "mixed"
	}
	exclude := append([]string{}, o.Exclude...)
	exclude = append(exclude, transport...)
	for _, ip := range o.SelfIPs {
		if p := net.ParseIP(ip); p != nil && p.To4() != nil {
			exclude = append(exclude, p.To4().String()+"/32")
		}
	}
	// 本站域名不发假 IP：拿到真实地址后按上面的排除直接走本机网络
	fakeFilter := []string{"*.lan", "+.local", "+.msftconnecttest.com", "+.msftncsi.com", "time.windows.com", "+.ntp.org"}
	var sysDNS []string
	for _, ip := range o.SystemDNS {
		if p := net.ParseIP(strings.TrimSpace(ip)); p != nil && p.To4() != nil && !p.IsLoopback() {
			sysDNS = append(sysDNS, p.To4().String())
		}
	}
	if len(sysDNS) > 0 {
		fakeFilter = append(fakeFilter, cloudInternal...)
		for _, d := range cloudInternal {
			dnsPolicy[d] = sysDNS
		}
	}
	if o.SelfDomain != "" {
		fakeFilter = append(fakeFilter, o.SelfDomain, "+."+o.SelfDomain)
	}
	sort.Strings(exclude)
	cfg := map[string]any{
		"mixed-port":          0,
		"allow-lan":           false,
		"mode":                "rule",
		"log-level":           "warning",
		"ipv6":                false,
		"unified-delay":       true,
		"find-process-mode":   "strict",
		"geodata-mode":        false,
		"geo-auto-update":     o.RuleBase != "",
		"geo-update-interval": 24,
		"external-controller": o.Controller,
		"secret":              o.Secret,
		"profile":             map[string]any{"store-selected": false, "store-fake-ip": false},
		"tun": map[string]any{
			"enable":                true,
			"stack":                 stack,
			"device":                "XTMesh",
			"auto-route":            true,
			"auto-detect-interface": true,
			"strict-route":          (len(o.Applications) > 0 || o.WindowsDNS) && !(o.WindowsDNS && o.WindowsIPv6Guard),
			"dns-hijack":            []string{"any:53", "tcp://any:53"},
			"route-exclude-address": exclude,
		},
		"dns": map[string]any{
			"enable":             true,
			"listen":             "127.0.0.1:1053",
			"ipv6":               false,
			"enhanced-mode":      "fake-ip",
			"fake-ip-range":      "198.18.0.1/16",
			"fake-ip-filter":     fakeFilter,
			"default-nameserver": []string{"223.5.5.5", "119.29.29.29"},
			"nameserver":         []string{"223.5.5.5", "119.29.29.29"},
			"nameserver-policy":  dnsPolicy,
		},
		"proxies": []map[string]any{{
			"name":           ExitProxy,
			"type":           "direct",
			"udp":            true,
			"interface-name": o.ExitIface,
		}},
		"rules": rules,
	}
	if len(o.Applications) > 0 || o.WindowsDNS {
		// All system DNS uses encrypted resolvers. Numeric endpoints avoid a bootstrap
		// lookup on the physical network; anything not known to be domestic resolves
		// through the selected exit.
		dns := cfg["dns"].(map[string]any)
		dns["nameserver"], dns["default-nameserver"] = exitDNS, exitDNS
		policy := protectedDNSPolicy(o, domains, exitDNS)
		if o.WindowsDNS {
			dns["listen"] = ""
			fakeFilter = append(fakeFilter, "+.xt-dns-probe.invalid", "+.zerotier.com", "+.zerotier.net")
			proxies := cfg["proxies"].([]map[string]any)
			for i, network := range o.ZeroTierDNS {
				key := "+." + network.Domain
				fakeFilter = append(fakeFilter, key)
				if len(network.Servers) == 0 || network.Interface == "" {
					policy[key] = []string{"rcode://server_failure"}
					continue
				}
				name := fmt.Sprintf("zt-dns-%d", i)
				proxies = append(proxies, map[string]any{"name": name, "type": "direct", "udp": true, "interface-name": network.Interface})
				servers := make([]string, 0, len(network.Servers)*2)
				for _, server := range network.Servers {
					addr := netip.AddrPortFrom(server, 53).String()
					servers = append(servers, "udp://"+addr+"#"+name, "tcp://"+addr+"#"+name)
				}
				policy[key] = servers
			}
			cfg["proxies"] = proxies
			dns["fake-ip-filter"] = fakeFilter
		}
		dns["nameserver-policy"] = policy
		cfg["log-level"] = "info"
	}
	if o.DisableDNSListener {
		cfg["dns"].(map[string]any)["listen"] = ""
	}
	if o.FakeIPRange != "" {
		cfg["dns"].(map[string]any)["fake-ip-range"] = o.FakeIPRange
	}
	if o.RuleBase != "" {
		base := strings.TrimRight(o.RuleBase, "/")
		cfg["geox-url"] = map[string]string{"mmdb": base + "/Country.mmdb", "geosite": base + "/geosite.dat"}
	}
	if len(providers) > 0 {
		cfg["rule-providers"] = providers
	}
	if len(o.ExcludeUIDs) > 0 {
		cfg["tun"].(map[string]any)["exclude-uid"] = o.ExcludeUIDs
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// Transport inputs must never broaden TUN exclusions into a default route or
// a user-supplied network. Each accepted endpoint is one public IPv4 host.
func transportPrefixes(endpoints []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range endpoints {
		ip := net.ParseIP(strings.TrimSpace(value)).To4()
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
			ip.IsLinkLocalUnicast() || ip[0] == 0 || ip[0] >= 240 ||
			(ip[0] == 100 && ip[1]&0xc0 == 64) ||
			(ip[0] == 198 && (ip[1] == 18 || ip[1] == 19)) {
			continue
		}
		prefix := ip.String() + "/32"
		if !seen[prefix] {
			seen[prefix] = true
			out = append(out, prefix)
		}
	}
	sort.Strings(out)
	return out
}

// domesticDNS is reached without the exit. Protected Windows DNS blocks plaintext
// port 53, so these must stay DoH endpoints.
var domesticDNS = []string{"https://223.5.5.5/dns-query", "https://1.12.12.12/dns-query"}

// protectedDNSPolicy resolves domestic-list domains domestically only in modes whose
// rules already dial them DIRECT from the user's own address, so the domestic
// resolver learns nothing the connection does not; resolving them abroad hands
// overseas CDN nodes to a mainland connection. Global mode and application
// protection send traffic of any domain through the exit, so every lookup stays there.
func protectedDNSPolicy(o Options, domains []string, exitDNS []string) map[string][]string {
	policy := map[string][]string{}
	if o.RegionalDNS.IsValid() || len(o.Applications) > 0 || (o.Mode != ModeSmart && o.Mode != ModeList) {
		return policy
	}
	// mihomo applies the first matching entry in file order, and encoding/json sorts
	// map keys, so these "+." exit entries precede the domestic list.
	for _, d := range domains {
		policy["+."+d] = exitDNS
	}
	if o.Mode == ModeSmart {
		addDomesticDirectDNS(policy)
	}
	// Not the smart-mode "direct" rule-set: providers finish loading seconds after the
	// resolver starts answering, and lookups in that window cache exit answers.
	// geosite is loaded while the configuration is parsed.
	policy["geosite:cn"] = domesticDNS
	return policy
}

func addDomesticDirectDNS(policy map[string][]string) {
	for _, domain := range domesticDirectDomains {
		key := "+." + domain
		if _, configured := policy[key]; !configured {
			policy[key] = domesticDNS
		}
	}
}
