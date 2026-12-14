// Package meshagent XT组网助手各系统共用的部分：本站接口客户端，以及后台每 30 秒一轮的判断
// （走哪个出口、出口通不通、该全局还是分流、回报网站）。改路由、启停分流内核这些和系统相关的事
// 交给 Platform，由 Windows 版（cmd/meshhelper）和 Linux 版（cmd/xtmesh）各自实现。
package meshagent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client 本站桌面端接口。
type Client struct {
	Base      string // 如 https://zero.kj1001.top
	UserAgent string // 如 XTMeshHelper/1.1.5
	HTTP      *http.Client
}

// APIError 接口返回的业务错误；Code 如 TOKEN_INVALID、FORBIDDEN。
type APIError struct {
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

// IsCode 错误是不是某个业务错误码。
func IsCode(err error, code string) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == code
}

func (c *Client) newRequest(method, path, token string, body []byte) (*http.Request, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.Base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req, nil
}

// Call 发请求并把 data 解到 out。token 为空时不带 Authorization。
func (c *Client) Call(method, path, token string, body, out any) error {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := c.newRequest(method, path, token, raw)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil && method == "GET" {
		// 只读请求偶尔被网络切换打断（如分流内核刚重启），隔一秒再试一次
		time.Sleep(time.Second)
		if req, err = c.newRequest(method, path, token, nil); err != nil {
			return err
		}
		resp, err = hc.Do(req)
	}
	if err != nil {
		return errors.New("连不上服务器，请检查网络：" + networkErrorText(err))
	}
	defer resp.Body.Close()
	var r struct {
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return fmt.Errorf("服务器返回异常（HTTP %d）", resp.StatusCode)
	}
	if !r.OK {
		if r.Message == "" {
			r.Message = "操作失败"
		}
		return &APIError{Code: r.Code, Message: r.Message}
	}
	if out != nil && len(r.Data) > 0 {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}

type RegionalDNS struct {
	Address string `json:"address"`
	Port    uint16 `json:"port"`
}

// Route 本机要走的出口（网站上已选好的）。Mode / Items 是网站上设的分流方式，空表示用本机设置。
type Route struct {
	NetworkID       string       `json:"network_id"`
	ExitID          int          `json:"exit_id"`
	ExitMember      string       `json:"exit_member"`
	Label           string       `json:"label"`
	Gateway         string       `json:"gateway"`
	Ready           bool         `json:"ready"`
	RegionalDNS     *RegionalDNS `json:"regional_dns,omitempty"`
	RegionalDNSPort uint16       `json:"regional_dns_port,omitempty"`
	Mode            string       `json:"mode"`
	Items           []string     `json:"items"`
	// Fallback 备用线路：同一台出口在本机另一个网络里的地址，主线路连不上时才用
	Fallback bool `json:"fallback"`
}

// Exit 网络里可选的一个出口。
type Exit struct {
	ExitMember string `json:"exit_member,omitempty"`
	ID         int    `json:"id"`
	Label      string `json:"label"`
	Ready      bool   `json:"ready"`
	Gateway    string `json:"gateway"` // 出口的 ZeroTier IP，用来测延迟
}

// Network 本机所在网络的可选出口与当前选择。
type Network struct {
	NetworkID      string `json:"network_id"`
	Name           string `json:"name"`
	IsExit         bool   `json:"is_exit"`
	CanChoose      bool   `json:"can_choose"`
	Exits          []Exit `json:"exits"`
	ChosenExitID   int    `json:"chosen_exit_id"`
	ChosenFallback bool   `json:"chosen_fallback,omitempty"`
	State          string `json:"state"`
	Message        string `json:"message"`
	Traffic        Usage  `json:"traffic"`
	Blocked        string `json:"blocked"` // 选了服务器出口但账号流量不够时的原因
}

// Quota 本账号的出口流量额度（只管服务器出口），每月 1 号重算。
type Quota struct {
	Unlimited bool   `json:"unlimited"`
	Quota     int64  `json:"quota"`
	Used      int64  `json:"used"`
	ExpiresAt string `json:"expires_at"`
	Allowed   bool   `json:"allowed"`
	// 会员额度（字节）；DeviceLimit>0 时会员出口最多这么多台设备同时使用（有单独购买的套餐时为 0，不限）
	MemberQuota int64 `json:"member_quota"`
	DeviceLimit int   `json:"device_limit"`
}

// Usage 本月（1 号起）本机经出口的流量。
type Usage struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// Command 网站后台发给本机的远程指令（apply / test / log / update）。
type Command struct {
	ID   int    `json:"id"`
	Type string `json:"type"`
}

// Config /api/desktop/mesh/config 的返回。
type Config struct {
	Routes              []Route   `json:"routes"`
	Networks            []Network `json:"networks"`
	Quota               *Quota    `json:"quota"`
	Commands            []Command `json:"commands"`
	LatencyWatchSeconds int       `json:"latency_watch_seconds"`
}

// ReportLatency 独立回报设备对出口的实测延迟，不改路由或领取远程指令。
func (c *Client) ReportLatency(token, node string, samples []LatencySample) (int, error) {
	var out struct {
		WatchSeconds int `json:"watch_seconds"`
	}
	err := c.Call("POST", "/api/desktop/mesh/latency", token, map[string]any{"node": node, "samples": samples}, &out)
	return out.WatchSeconds, err
}

// FetchConfig 本机要走的出口和各网络可选出口。extra 是随请求带给网站后台的设备信息
// （host 主机名、status 本机出口状态、cmd=1 支持远程指令），可为空。
// networkErrorText 去掉 url.Error 自带的完整请求地址。请求地址的查询参数携带上一轮状态
// （含上一次错误文本），原样拼接会让错误逐轮自我嵌套，最终撑爆状态接口。
func networkErrorText(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err.Error()
	}
	return err.Error()
}

func (c *Client) FetchConfig(token, node string, networks []string, extra url.Values) (Config, error) {
	var cfg Config
	q := url.Values{"node": {node}, "networks": {strings.Join(networks, ",")}}
	for k, v := range extra {
		q[k] = v
	}
	err := c.Call("GET", "/api/desktop/mesh/config?"+q.Encode(), token, nil, &cfg)
	return cfg, err
}

// CommandResult 回报远程指令的执行结果。
func (c *Client) CommandResult(token, node string, id int, ok bool, output string) error {
	return c.Call("POST", "/api/desktop/mesh/command-result", token, map[string]any{"node": node, "id": id, "ok": ok, "output": output}, nil)
}

// Choose 替本机选出口（exitID=0 表示不走出口）。
func (c *Client) Choose(token, node, networkID string, exitID int) error {
	return c.Call("POST", "/api/desktop/mesh/choose", token, map[string]any{"node": node, "network_id": networkID, "exit_id": exitID}, nil)
}

// Report 回报本机出口是否已生效。
func (c *Client) Report(token, node, networkID string, ok bool, message string) error {
	return c.Call("POST", "/api/desktop/mesh/report", token, map[string]any{"node": node, "network_id": networkID, "ok": ok, "message": message}, nil)
}
