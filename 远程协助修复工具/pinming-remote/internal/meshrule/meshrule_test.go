package meshrule

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func opts(mode string, items ...string) Options {
	return Options{
		Settings:   Settings{Mode: mode, Items: items},
		ExitIface:  "ZeroTier One [aabbccdd02d2e5cc]",
		Exclude:    []string{"192.168.42.0/24", "10.0.0.0/8", "192.168.0.0/16"},
		Controller: "127.0.0.1:19190",
		Secret:     "s3cret",
		SelfDomain: "kj1001.top",
		RuleBase:   "https://zero.kj1001.top/downloads/mesh-rules",
		SelfIPs:    []string{"203.0.113.10", "bad", "::1"},
	}
}

func rulesOf(t *testing.T, b []byte) []string {
	t.Helper()
	var c struct {
		Rules []string `json:"rules"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c.Rules
}

func TestParseItems(t *testing.T) {
	d, c, bad := ParseItems([]string{
		"https://www.Google.com/search?q=1", "github.com", "*.openai.com", "+.x.ai", "github.com",
		"8.8.8.8", "1.0.0.0/24", "203.0.113.5/16", "# 注释", "", "不是网址", "1.2.3.4:443", "::1", "localhost",
	})
	if !reflect.DeepEqual(d, []string{"www.google.com", "github.com", "openai.com", "x.ai"}) {
		t.Errorf("domains = %v", d)
	}
	if !reflect.DeepEqual(c, []string{"8.8.8.8/32", "1.0.0.0/24", "203.0.0.0/16", "1.2.3.4/32"}) {
		t.Errorf("cidrs = %v", c)
	}
	if !reflect.DeepEqual(bad, []string{"不是网址", "::1", "localhost"}) {
		t.Errorf("bad = %v", bad)
	}
}

func TestSmartRules(t *testing.T) {
	b, err := Config(opts(ModeSmart, "chatgpt.com"))
	if err != nil {
		t.Fatal(err)
	}
	r := rulesOf(t, b)
	if r[0] != "PROCESS-NAME,zerotier-one_x64.exe,DIRECT" || r[len(r)-1] != "MATCH,出口" {
		t.Fatalf("rules = %v", r)
	}
	// 与 Clash Verge 常用的 Loyalsoldier 白名单模式同序
	want := []string{"DOMAIN-SUFFIX,chatgpt.com,出口", "DOMAIN-SUFFIX,qcc.com,DIRECT", "DOMAIN-SUFFIX,qichacha.com,DIRECT",
		"DOMAIN-SUFFIX,juhe.cn,DIRECT", "RULE-SET,applications,DIRECT", "RULE-SET,private,DIRECT", "RULE-SET,icloud,DIRECT",
		"RULE-SET,apple,DIRECT", "RULE-SET,google,出口", "RULE-SET,proxy,出口", "RULE-SET,direct,DIRECT",
		"RULE-SET,lancidr,DIRECT,no-resolve", "RULE-SET,cncidr,DIRECT,no-resolve", "RULE-SET,telegramcidr,出口,no-resolve",
		"GEOIP,LAN,DIRECT", "GEOIP,CN,DIRECT", "MATCH,出口"}
	start := -1
	for i, x := range r {
		if x == want[0] {
			start = i
		}
	}
	if start < 0 || !reflect.DeepEqual(r[start:], want) {
		t.Fatalf("smart rules = %v", r)
	}
	for _, s := range []string{`"interface-name": "ZeroTier One [aabbccdd02d2e5cc]"`, `"geosite:geolocation-!cn"`,
		`"url": "https://zero.kj1001.top/downloads/mesh-rules/cncidr.txt"`, `"interval": 86400`, `"geo-auto-update": true`} {
		if !strings.Contains(string(b), s) {
			t.Fatalf("config missing %s:\n%s", s, b)
		}
	}
}

func TestSmartDomesticDirectRespectsExplicitExit(t *testing.T) {
	o := opts(ModeSmart, "juhe.cn")
	b, err := Config(o)
	if err != nil {
		t.Fatal(err)
	}
	rules := rulesOf(t, b)
	forced := slices.Index(rules, "DOMAIN-SUFFIX,juhe.cn,"+ExitProxy)
	direct := slices.Index(rules, "DOMAIN-SUFFIX,juhe.cn,DIRECT")
	if forced < 0 || forced >= direct {
		t.Fatalf("explicit exit must precede domestic defaults: %v", rules)
	}
	var config protectedDNSConfig
	if err := json.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	if policy := config.DNS.Policy["+.juhe.cn"]; len(policy) == 0 || !strings.HasSuffix(policy[0], "#"+ExitProxy) {
		t.Fatalf("explicit exit DNS overridden: %v", policy)
	}
}

// 本站不走假 IP、不进虚拟网卡：内核重启时助手和网站的连接不会被掐断
func TestSelfSiteBypassesTun(t *testing.T) {
	b, err := Config(opts(ModeSmart))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Tun struct {
			Exclude []string `json:"route-exclude-address"`
		} `json:"tun"`
		DNS struct {
			Filter []string `json:"fake-ip-filter"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if !contains(c.Tun.Exclude, "203.0.113.10/32") || contains(c.Tun.Exclude, "bad/32") || len(c.Tun.Exclude) != 4 {
		t.Errorf("route-exclude-address = %v", c.Tun.Exclude)
	}
	if !contains(c.DNS.Filter, "kj1001.top") || !contains(c.DNS.Filter, "+.kj1001.top") {
		t.Errorf("fake-ip-filter = %v", c.DNS.Filter)
	}
}

// Linux 服务器：gvisor 协议栈（不经系统防火墙）；云厂商内网域名交给本机原来的 DNS、不发假 IP
func TestLinuxStackAndCloudDNS(t *testing.T) {
	o := opts(ModeSmart)
	o.Stack = "gvisor"
	o.SystemDNS = []string{"183.60.83.19", "127.0.0.53", "bad"}
	b, err := Config(o)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Tun struct {
			Stack string `json:"stack"`
		} `json:"tun"`
		DNS struct {
			Filter []string            `json:"fake-ip-filter"`
			Policy map[string][]string `json:"nameserver-policy"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Tun.Stack != "gvisor" {
		t.Errorf("stack = %q", c.Tun.Stack)
	}
	if !reflect.DeepEqual(c.DNS.Policy["+.tencentyun.com"], []string{"183.60.83.19"}) || !contains(c.DNS.Filter, "+.tencentyun.com") {
		t.Errorf("cloud internal domains not sent to system DNS: policy=%v filter=%v", c.DNS.Policy, c.DNS.Filter)
	}
	// 默认（Windows）不变
	b, _ = Config(opts(ModeSmart))
	if !strings.Contains(string(b), `"stack": "mixed"`) || strings.Contains(string(b), "tencentyun") {
		t.Error("defaults changed for Windows")
	}
}

func TestListRules(t *testing.T) {
	b, err := Config(opts(ModeList, "github.com", "8.8.8.0/24"))
	if err != nil {
		t.Fatal(err)
	}
	r := rulesOf(t, b)
	if r[len(r)-1] != "MATCH,DIRECT" || !contains(r, "DOMAIN-SUFFIX,github.com,出口") || !contains(r, "IP-CIDR,8.8.8.0/24,出口,no-resolve") {
		t.Fatalf("rules = %v", r)
	}
	if contains(r, "GEOSITE,cn,DIRECT") {
		t.Fatal("list mode must not use geo rules")
	}
}

func TestConfigRejects(t *testing.T) {
	if _, err := Config(opts(ModeGlobal)); err == nil {
		t.Error("global mode should not build a core config")
	}
	if _, err := Config(opts(ModeList, "不是网址")); err == nil {
		t.Error("empty list mode accepted")
	}
	o := opts(ModeSmart)
	o.ExitIface = ""
	if _, err := Config(o); err == nil {
		t.Error("missing exit interface accepted")
	}
}

// 设置 MIHOMO_BIN（和 Country.mmdb、geosite.dat 同目录）时，用真内核校验配置能被解析。
func TestConfigAcceptedByMihomo(t *testing.T) {
	bin := os.Getenv("MIHOMO_BIN")
	if bin == "" {
		t.Skip("MIHOMO_BIN 未设置")
	}
	linux := opts(ModeSmart)
	linux.ExcludeUIDs = []int{998}
	linux.Stack = "gvisor"
	linux.SystemDNS = []string{"183.60.83.19", "127.0.0.53"}
	for _, o := range []Options{opts(ModeSmart, "chatgpt.com"), opts(ModeList, "github.com", "openai.com", "8.8.8.0/24"), linux} {
		dir := t.TempDir()
		for _, f := range []string{"Country.mmdb", "geosite.dat"} {
			src, err := os.ReadFile(filepath.Join(filepath.Dir(bin), f))
			if err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(dir, f), src, 0600)
		}
		// 规则集用本站镜像下来的文件，免得 -t 去联网
		_ = os.MkdirAll(filepath.Join(dir, "ruleset"), 0700)
		for _, rs := range RuleSets {
			if src, err := os.ReadFile(filepath.Join(os.Getenv("MESH_RULES_DIR"), rs.Name+".txt")); err == nil {
				_ = os.WriteFile(filepath.Join(dir, "ruleset", rs.Name+".yaml"), src, 0600)
			}
		}
		b, _ := Config(o)
		cfg := filepath.Join(dir, "config.yaml")
		_ = os.WriteFile(cfg, b, 0600)
		out, err := exec.Command(bin, "-t", "-d", dir, "-f", cfg).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "test is successful") {
			t.Fatalf("mihomo rejected %s config: %v\n%s", o.Mode, err, out)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
