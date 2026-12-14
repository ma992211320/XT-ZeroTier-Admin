package meshtimezone

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"time"

	"pinming-remote/internal/meshpreflight"
)

// Observation comes from an HTTPS IP echo on the chosen connection. A user's
// endpoint label, gateway's private address or the machine's locale is not used.
type Observation struct {
	IP         string    `json:"ip"`
	Country    string    `json:"country"`
	Source     string    `json:"source"`
	IANA       string    `json:"iana,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
}

const geoURL = "https://api.ip.sb/geoip"

// Locate fills the time zone for a multi-zone country. The geolocation
// endpoint must see the same public address as the exit probe.
func Locate(ctx context.Context, client *http.Client, observed Observation) (Observation, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geoURL, nil)
	if err != nil {
		return observed, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "XTMeshHelper-TimeZone/1.0")
	resp, err := c.Do(req)
	if err != nil {
		return observed, fmt.Errorf("美国出口时区定位请求失败")
	}
	defer resp.Body.Close()
	var value struct {
		IP      string `json:"ip"`
		Country string `json:"country_code"`
		IANA    string `json:"timezone"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if resp.StatusCode != http.StatusOK || err != nil || len(raw) > 8192 || json.Unmarshal(raw, &value) != nil {
		return observed, fmt.Errorf("美国出口时区定位服务未返回有效结果")
	}
	ip, err := netip.ParseAddr(value.IP)
	if err != nil || ip.Unmap().String() != observed.IP || value.Country != observed.Country {
		return observed, fmt.Errorf("时区定位和出口检测看到的公网 IP 或国家不同，保留当前时区")
	}
	observed.IANA = value.IANA
	observed.Source = geoURL
	return observed, nil
}

var observationURLs = []string{
	"https://api.anthropic.com/cdn-cgi/trace",
	"https://www.cloudflare.com/cdn-cgi/trace",
}

// Observe retries only over the supplied, explicitly routed client. It never
// uses http.DefaultClient, environment proxies or a direct-network fallback.
func Observe(ctx context.Context, client *http.Client) (Observation, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, target := range observationURLs {
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		observed, err := observeAt(probeCtx, &c, target)
		cancel()
		if err == nil {
			return observed, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return Observation{}, fmt.Errorf("未取得当前联网出口的有效公网 IP 和地区，保留当前时区")
}

func observeAt(ctx context.Context, client *http.Client, target string) (Observation, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Observation{}, err
	}
	request.Header.Set("Cache-Control", "no-cache")
	response, err := client.Do(request)
	if err != nil {
		return Observation{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Observation{}, fmt.Errorf("IP 检测未返回有效结果")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8193))
	if err != nil || len(raw) > 8192 {
		return Observation{}, fmt.Errorf("IP 检测响应无效")
	}
	ip, country, _, err := meshpreflight.ParseTrace(string(raw))
	if err != nil {
		return Observation{}, err
	}
	return Observation{IP: ip, Country: country, Source: target, ObservedAt: time.Now().UTC()}, nil
}
