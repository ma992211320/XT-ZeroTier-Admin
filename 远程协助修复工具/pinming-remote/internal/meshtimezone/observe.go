package meshtimezone

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"pinming-remote/internal/meshpreflight"
)

// Observation comes from an HTTPS IP echo on the chosen connection. A user's
// endpoint label, gateway's private address or the machine's locale is not used.
type Observation struct {
	IP         string    `json:"ip"`
	Country    string    `json:"country"`
	Source     string    `json:"source"`
	ObservedAt time.Time `json:"observedAt"`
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
