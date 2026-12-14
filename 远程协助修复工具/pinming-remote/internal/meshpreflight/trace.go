// Package meshpreflight reports observations without fallback addresses or scores.
package meshpreflight

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

var Domains = []string{"claude.ai", "api.anthropic.com", "platform.claude.com"}

type Trace struct {
	Domain    string `json:"domain"`
	State     string `json:"state"`
	IP        string `json:"ip,omitempty"`
	Country   string `json:"country,omitempty"`
	Warp      string `json:"warp,omitempty"`
	HTTP      int    `json:"http,omitempty"`
	LatencyMS int64  `json:"latencyMS"`
	Detail    string `json:"detail"`
}

func ParseTrace(raw string) (ip, country, warp string, err error) {
	values := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || (key != "ip" && key != "loc" && key != "warp") {
			continue
		}
		if _, exists := values[key]; exists {
			return "", "", "", fmt.Errorf("trace 字段重复")
		}
		values[key] = value
	}
	address, e := netip.ParseAddr(values["ip"])
	if e != nil || !address.IsGlobalUnicast() || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() || address.Zone() != "" || netip.MustParsePrefix("198.18.0.0/15").Contains(address) {
		return "", "", "", fmt.Errorf("trace 未返回有效公网 IP")
	}
	country = values["loc"]
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return "", "", "", fmt.Errorf("trace 未返回有效地区")
	}
	warp = values["warp"]
	if warp != "on" && warp != "off" && warp != "plus" {
		warp = "unknown"
	}
	return address.Unmap().String(), country, warp, nil
}

// Probe never follows redirects: a login/challenge/other host is not trace proof.
// client must be explicitly bound to the chosen exit; no environment proxy or
// direct-network retry is introduced here.
func Probe(ctx context.Context, client *http.Client, domain string) (result Trace) {
	result.Domain, result.State = domain, "unknown"
	start := time.Now()
	defer func() { result.LatencyMS = time.Since(start).Milliseconds() }()
	allowed := false
	for _, d := range Domains {
		if domain == d {
			allowed = true
		}
	}
	if !allowed {
		result.Detail = "不支持的检测域名"
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/cdn-cgi/trace", nil)
	if err != nil {
		result.Detail = "创建检测请求失败"
		return
	}
	req.Header.Set("Cache-Control", "no-cache")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := c.Do(req)
	if err != nil {
		result.Detail = "连接失败或超时；未取得该域名出口"
		return
	}
	defer response.Body.Close()
	result.HTTP = response.StatusCode
	if response.StatusCode != http.StatusOK {
		result.Detail = fmt.Sprintf("HTTP %d；未取得 trace，不能判断该域名出口", response.StatusCode)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8193))
	if err != nil || len(raw) > 8192 {
		result.Detail = "trace 响应读取失败或过大"
		return
	}
	result.IP, result.Country, result.Warp, err = ParseTrace(string(raw))
	if err != nil {
		result.Detail = err.Error()
		return
	}
	result.State, result.Detail = "observed", "该域名 trace 返回的地址；仅证明本次检测链路，不代表账号或业务请求可用"
	return
}

func Run(ctx context.Context, client *http.Client) []Trace {
	results := make([]Trace, len(Domains))
	var wg sync.WaitGroup
	for i, domain := range Domains {
		wg.Add(1)
		go func(i int, domain string) { defer wg.Done(); results[i] = Probe(ctx, client, domain) }(i, domain)
	}
	wg.Wait()
	return results
}

func Consistency(traces []Trace) string {
	if len(traces) != len(Domains) {
		return "unknown"
	}
	seen := map[string]bool{}
	ip, country := "", ""
	different := false
	for _, t := range traces {
		allowed := false
		for _, d := range Domains {
			if d == t.Domain {
				allowed = true
			}
		}
		if !allowed || seen[t.Domain] || t.State != "observed" || t.IP == "" || t.Country == "" {
			return "unknown"
		}
		seen[t.Domain] = true
		if ip == "" {
			ip, country = t.IP, t.Country
		} else if ip != t.IP || country != t.Country {
			different = true
		}
	}
	if different {
		return "different"
	}
	return "same"
}
