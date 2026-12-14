package unlock

// 经出口测试用的 HTTP 客户端：连接由调用方给的 Dialer 建立（Windows 用 IP_UNICAST_IF、
// Linux 用 SO_BINDTODEVICE 绑定出口所在的 ZeroTier 网卡），域名经同一网卡用 DoH 解析——
// 分流时系统 DNS 返回的是虚拟网卡的假 IP，不能用。

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
)

// ExitClient 所有连接都经 d 建立（只走 IPv4）。
func ExitClient(d *net.Dialer) *http.Client {
	raw := &http.Transport{IdleConnTimeout: 30 * time.Second, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp4", addr)
	}}
	doh := &http.Client{Transport: raw, Timeout: 8 * time.Second}
	return exitClient(d, func(ctx context.Context, host string) (string, error) {
		return resolveDoH(ctx, doh, host)
	})
}

// ExitClientWithDNS uses the selected exit's numeric endpoint exclusively.
func ExitClientWithDNS(d *net.Dialer, endpoint string) *http.Client {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp4", endpoint)
		},
	}
	return exitClient(d, func(ctx context.Context, host string) (string, error) {
		addrs, err := resolver.LookupNetIP(ctx, "ip4", host)
		if err != nil {
			return "", err
		}
		if len(addrs) == 0 {
			return "", errors.New("出口递归 DNS 未返回 IPv4 地址")
		}
		return addrs[0].String(), nil
	})
}

func exitClient(d *net.Dialer, resolve func(context.Context, string) (string, error)) *http.Client {
	tr := &http.Transport{
		IdleConnTimeout: 30 * time.Second,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if net.ParseIP(host) == nil {
				if host, err = resolve(ctx, host); err != nil {
					return nil, err
				}
			}
			return d.DialContext(ctx, "tcp4", net.JoinHostPort(host, port))
		},
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: 20 * time.Second}
}

// resolveDoH 用 DoH 查 A 记录，Cloudflare 不通再试 Google。
func resolveDoH(ctx context.Context, c *http.Client, host string) (string, error) {
	for _, base := range []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/resolve"} {
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"?type=A&name="+url.QueryEscape(host), nil)
		req.Header.Set("Accept", "application/dns-json")
		resp, err := c.Do(req)
		if err != nil {
			continue
		}
		var r struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		err = json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if err != nil {
			continue
		}
		for _, a := range r.Answer {
			if a.Type == 1 && net.ParseIP(a.Data).To4() != nil {
				return a.Data, nil
			}
		}
	}
	return "", errors.New("经出口解析域名失败：" + host)
}
