// Package meshclash coordinates only an explicitly discovered local Clash
// controller. Health checks traverse its proxy listener, never the default route.
package meshclash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Endpoint struct {
	Address string
	Pipe    string
	Secret  string
}

// Endpoints reads each local control transport independently. A stale pipe must
// not hide a usable loopback TCP controller from the same configuration.
func ReadControl(raw []byte) (Endpoint, error) {
	var f struct {
		Address string `yaml:"external-controller"`
		Pipe    string `yaml:"external-controller-pipe"`
		Secret  string `yaml:"secret"`
	}
	if len(raw) > 8<<20 {
		return Endpoint{}, fmt.Errorf("Clash 配置过大")
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return Endpoint{}, fmt.Errorf("无法解析 Clash 本机控制配置")
	}
	return Endpoint{Address: f.Address, Pipe: f.Pipe, Secret: f.Secret}, nil
}
func Endpoints(raw []byte) ([]Endpoint, error) {
	e, err := ReadControl(raw)
	if err != nil {
		return nil, err
	}
	return ValidateEndpoints(e)
}
func ValidateEndpoints(e Endpoint) ([]Endpoint, error) {
	var out []Endpoint
	if ValidPipe(e.Pipe) {
		out = append(out, Endpoint{Pipe: e.Pipe, Secret: e.Secret})
	}
	address := strings.TrimSpace(e.Address)
	if strings.HasPrefix(address, ":") {
		address = "127.0.0.1" + address
	}
	if host, port, err := net.SplitHostPort(address); err == nil {
		ip := net.ParseIP(host)
		if host == "localhost" || host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
			ip = net.ParseIP(host)
		}
		n, err := strconv.Atoi(port)
		if err == nil && n > 0 && n <= 65535 && ip != nil && ip.IsLoopback() {
			out = append(out, Endpoint{Address: net.JoinHostPort(host, port), Secret: e.Secret})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Clash 未提供受支持的本机管理接口（仅允许本机管道及回环 TCP）")
	}
	return out, nil
}
func ValidPipe(pipe string) bool {
	const prefix = `\\.\pipe\`
	if !strings.HasPrefix(strings.ToLower(pipe), prefix) {
		return false
	}
	base := strings.ToLower(pipe[len(prefix):])
	if base == "clash-verge" {
		return true
	}
	if base != "verge-mihomo" && !strings.HasPrefix(base, "verge-mihomo-") {
		return false
	}
	if len(base) > 200 {
		return false
	}
	for _, c := range base {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
func Parse(raw []byte) (Endpoint, error) {
	endpoints, err := Endpoints(raw)
	if err != nil {
		return Endpoint{}, err
	}
	return endpoints[0], nil
}

// StartupOverrides uses only control/config flags from the verified running
// core. Other command-line values are neither executed nor logged.
type StartupOverrides struct {
	Directory, File, Address, Pipe, Secret string
	HasAddress, HasPipe, HasSecret         bool
}

func Startup(args []string) StartupOverrides {
	var o StartupOverrides
	for i := 1; i < len(args); i++ {
		flag, value, inline := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		switch flag {
		case "d", "f", "ext-ctl", "ext-ctl-pipe", "secret":
		default:
			continue
		}
		if !inline {
			if i+1 >= len(args) {
				continue
			}
			i++
			value = args[i]
		}
		switch flag {
		case "d":
			o.Directory = value
		case "f":
			o.File = value
		case "ext-ctl":
			o.Address = value
			o.HasAddress = true
		case "ext-ctl-pipe":
			o.Pipe = value
			o.HasPipe = true
		case "secret":
			o.Secret = value
			o.HasSecret = true
		}
	}
	return o
}

type Config struct {
	MixedPort int `json:"mixed-port"`
	Port      int `json:"port"`
	Tun       struct {
		Enable *bool  `json:"enable"`
		Device string `json:"device"`
	} `json:"tun"`
}

func (c Config) ProxyPort() int {
	if c.MixedPort > 0 {
		return c.MixedPort
	}
	return c.Port
}

type ControlTransportError struct{ Reason string }

func (e *ControlTransportError) Error() string { return e.Reason }

type Client struct {
	HTTP   *http.Client
	URL    string
	Secret string
}

func (c *Client) request(ctx context.Context, method, path string, payload any, out any) error {
	return c.requestLimit(ctx, method, path, payload, out, 1<<20)
}

func (c *Client) requestLimit(ctx context.Context, method, path string, payload any, out any, limit int64) error {
	var body io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return fmt.Errorf("Clash 管理请求无效")
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	req.Header.Set("Content-Type", "application/json")
	response, err := c.HTTP.Do(req)
	if err != nil {
		var local *ControlTransportError
		if errors.As(err, &local) {
			return fmt.Errorf("Clash 本机管理接口不可达：%s", local.Reason)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("Clash 本机管理接口连接超时")
		}
		return fmt.Errorf("Clash 本机管理接口不可达")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Clash 管理接口返回 HTTP %d", response.StatusCode)
	}
	if out != nil {
		if err = json.NewDecoder(io.LimitReader(response.Body, limit)).Decode(out); err != nil {
			return fmt.Errorf("Clash 管理接口返回数据无效")
		}
	}
	return nil
}
func (c *Client) Config(ctx context.Context) (Config, error) {
	var cfg Config
	err := c.request(ctx, "GET", "/configs", nil, &cfg)
	if err == nil && (cfg.Tun.Enable == nil || cfg.ProxyPort() < 0 || cfg.ProxyPort() > 65535) {
		err = fmt.Errorf("Clash 返回的 TUN 状态缺失或代理端口无效")
	}
	return cfg, err
}
func (c *Client) SetTUN(ctx context.Context, enabled bool) error {
	if err := c.request(ctx, "PATCH", "/configs", map[string]any{"tun": map[string]bool{"enable": enabled}}, nil); err != nil {
		return err
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	if *cfg.Tun.Enable != enabled {
		return fmt.Errorf("Clash TUN 切换后校验失败")
	}
	return nil
}

var ProbeURLs = []string{"https://www.gstatic.com/generate_204", "https://cp.cloudflare.com/generate_204"}

// Probe accepts only a TLS-verified 204 from a known foreign connectivity URL.
// A local listener, a CONNECT reply or an HTTP error alone is not healthy.
func Probe(ctx context.Context, port int) bool { return ProbeTargets(ctx, port, ProbeURLs) }
func ProbeTargets(ctx context.Context, port int, targets []string) bool {
	if port < 1 || port > 65535 {
		return false
	}
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	t := &http.Transport{Proxy: http.ProxyURL(proxy), DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, TLSHandshakeTimeout: 4 * time.Second, DisableKeepAlives: true}
	defer t.CloseIdleConnections()
	client := &http.Client{Transport: t, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return ProbeClient(ctx, client, targets)
}

func ProbeClient(ctx context.Context, client *http.Client, targets []string) bool {
	results := make(chan bool, len(targets))
	for _, target := range targets {
		go func(target string) {
			if !strings.HasPrefix(target, "https://") {
				results <- false
				return
			}
			req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
			if err != nil {
				results <- false
				return
			}
			resp, err := client.Do(req)
			if err != nil {
				results <- false
				return
			}
			resp.Body.Close()
			results <- resp.StatusCode == 204
		}(target)
	}
	for range targets {
		select {
		case ok := <-results:
			if ok {
				return true
			}
		case <-ctx.Done():
			return false
		}
	}
	return false
}

// Hysteresis prevents one bad request or one good retry from flapping owners.
type Monitor struct{ Failures, Successes int }

func (m *Monitor) Observe(healthy bool, takeover bool) string {
	if healthy {
		m.Failures = 0
		m.Successes++
		if !takeover || m.Successes >= 2 {
			return "clash"
		}
		return "xt"
	}
	m.Successes = 0
	m.Failures++
	if takeover || m.Failures >= 3 {
		return "xt"
	}
	return "clash"
}
