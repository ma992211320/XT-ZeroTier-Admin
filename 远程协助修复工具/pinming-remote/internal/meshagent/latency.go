package meshagent

import (
	"context"
	"net"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// LatencySample 本机对出口组网 IP 的 ICMP RTT，-1 表示超时；AgeMS 避免依赖设备时钟。
type LatencySample struct {
	NetworkID string `json:"network_id"`
	ExitID    int    `json:"exit_id"`
	Gateway   string `json:"gateway"`
	LatencyMS int    `json:"latency_ms"`
	AgeMS     int64  `json:"age_ms"`
}

// LatencyReporter 仅在管理员查看时每 5 秒测速。独立于路由检查，测速不会切换出口。
type LatencyReporter struct {
	Probe       func(string) int
	Report      func(token, node string, samples []LatencySample) (int, error)
	mu          sync.Mutex
	token, node string
	targets     []LatencySample
	until       time.Time
	wake        chan struct{}
}

func NewLatencyReporter(probe func(string) int, report func(string, string, []LatencySample) (int, error)) *LatencyReporter {
	return &LatencyReporter{Probe: probe, Report: report, wake: make(chan struct{}, 1)}
}

func (r *LatencyReporter) Configure(token, node string, nets []string, networks []Network, seconds int) {
	targets := []LatencySample{}
	for _, n := range networks {
		if !contains(nets, n.NetworkID) {
			continue
		}
		for _, e := range n.Exits {
			if len(targets) >= 200 {
				break
			}
			if !e.Ready || e.ID <= 0 || net.ParseIP(e.Gateway) == nil {
				continue
			}
			targets = append(targets, LatencySample{NetworkID: n.NetworkID, ExitID: e.ID, Gateway: e.Gateway})
		}
	}
	r.mu.Lock()
	wasWatching := time.Now().Before(r.until)
	r.token, r.node, r.targets = token, node, targets
	r.until = time.Now().Add(time.Duration(seconds) * time.Second)
	r.mu.Unlock()
	if seconds > 0 && !wasWatching {
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
}

func (r *LatencyReporter) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Once()
		case <-r.wake:
			r.Once()
		}
	}
}

// Once 有界并发；同一 IP 只测一次，全部出口测完才原子回报本轮快照。
func (r *LatencyReporter) Once() {
	r.mu.Lock()
	token, node, until := r.token, r.node, r.until
	samples := append([]LatencySample(nil), r.targets...)
	r.mu.Unlock()
	if token == "" || node == "" || !time.Now().Before(until) || len(samples) == 0 {
		return
	}
	type measured struct {
		ms int
		at time.Time
	}
	results := map[string]measured{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, s := range samples {
		if _, ok := results[s.Gateway]; ok {
			continue
		}
		results[s.Gateway] = measured{ms: -1}
	}
	gateways := make([]string, 0, len(results))
	for gateway := range results {
		gateways = append(gateways, gateway)
	}
	for _, gateway := range gateways {
		wg.Add(1)
		go func(gateway string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ms := r.Probe(gateway)
			mu.Lock()
			results[gateway] = measured{ms: ms, at: time.Now()}
			mu.Unlock()
		}(gateway)
	}
	wg.Wait()
	for i := range samples {
		m := results[samples[i].Gateway]
		samples[i].LatencyMS, samples[i].AgeMS = m.ms, time.Since(m.at).Milliseconds()
	}
	r.mu.Lock()
	valid := r.token == token && r.node == node && time.Now().Before(r.until)
	r.mu.Unlock()
	if !valid {
		return
	}
	seconds, err := r.Report(token, node, samples)
	if err == nil {
		r.mu.Lock()
		if r.token == token && r.node == node {
			r.until = time.Now().Add(time.Duration(seconds) * time.Second)
		}
		r.mu.Unlock()
	}
}

var pingReply = regexp.MustCompile(`(?i)time[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)

// ParsePingLatency Linux ping 的单包往返时间，取成功回包的平均值。
func ParsePingLatency(out string) int {
	matches := pingReply.FindAllStringSubmatch(out, -1)
	if len(matches) == 0 {
		return -1
	}
	var sum float64
	for _, m := range matches {
		n, _ := strconv.ParseFloat(m[1], 64)
		sum += n
	}
	return int(sum/float64(len(matches)) + 0.5)
}
