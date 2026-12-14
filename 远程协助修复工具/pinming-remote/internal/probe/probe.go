// Package probe 协助端探测原语：本机 ZeroTier 状态、ping、TCP/HTTP 探测、
// Agent JSON 接口。对应 RemoteAssist.ps1 的探测函数。
package probe

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/model"
	"pinming-remote/internal/winsys"
)

// ---------------------------------------------------------------------------
// 本机 ZeroTier
// ---------------------------------------------------------------------------

// ZeroTierInfo 本机 ZeroTier 状态。
type ZeroTierInfo struct {
	Installed      bool
	ServiceRunning bool
	ServiceStatus  string
	NodeID         string
	Version        string
	State          string
	NetworksOk     bool
	Networks       []string
	IPs            []string
	Profile        string
	InfoRaw        string
}

var (
	rxZtInfo  = regexp.MustCompile(`info\s+(\S+)\s+(\S+)\s+(\S+)`)
	rxZtNet   = regexp.MustCompile(`listnetworks\s+(\S+)\s+(\S+)\s+\S+\s+(\S+)`)
	rxIPv4Net = regexp.MustCompile(`(\d{1,3}(?:\.\d{1,3}){3})/\d+`)
)

// LocalZeroTier 采集本机 ZeroTier 服务/节点/网络/IP/网络类别。
func LocalZeroTier() ZeroTierInfo {
	zt := ZeroTierInfo{ServiceStatus: "未安装"}
	svcStatus, svcFound := winsys.ServiceStatus("ZeroTierOneService")
	if svcFound {
		zt.ServiceStatus = svcStatus
		zt.ServiceRunning = svcStatus == "Running"
	}
	cli := winsys.FindZeroTierCli()
	zt.Installed = svcFound || cli != ""

	zt.InfoRaw = winsys.RunZeroTierCli("info")
	if m := rxZtInfo.FindStringSubmatch(zt.InfoRaw); m != nil {
		zt.NodeID, zt.Version, zt.State = m[1], m[2], m[3]
	}
	nets := winsys.RunZeroTierCli("listnetworks")
	for _, ln := range strings.Split(nets, "\n") {
		ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
		if m := rxZtNet.FindStringSubmatch(ln); m != nil && !strings.Contains(ln, "<nwid>") {
			zt.Networks = append(zt.Networks, ln)
			if m[3] == "OK" {
				zt.NetworksOk = true
			}
		}
		if m := rxIPv4Net.FindStringSubmatch(ln); m != nil {
			zt.IPs = appendUnique(zt.IPs, m[1])
		}
	}
	if len(zt.IPs) == 0 {
		zt.IPs = winsys.ZeroTierAdapterIPs()
	}
	zt.Profile = winsys.ZeroTierNetworkCategory()
	return zt
}

// SameLan 判断锁主机 IP 是否与本机某个 ZeroTier IP 同网段（前三段相同）。
func SameLan(hostIP string, localIPs []string) bool {
	hp := strings.Split(hostIP, ".")
	if len(hp) != 4 {
		return false
	}
	h := strings.Join(hp[:3], ".")
	for _, ip := range localIPs {
		p := strings.Split(ip, ".")
		if len(p) == 4 && strings.Join(p[:3], ".") == h {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// ping / TCP / HTTP
// ---------------------------------------------------------------------------

// PingResult ping 探测结果。
type PingResult struct {
	Ok     bool
	Ms     int
	Detail string
}

var rxPingReply = regexp.MustCompile(`(?i)(?:时间|time)\s*[=<]\s*(\d+)\s*ms`)

// Ping 用系统 ping 命令探测（中英文输出都能解析）。
func Ping(ip string, count int) PingResult {
	out, _ := winsys.RunHidden(time.Duration(count)*3*time.Second+4*time.Second,
		"ping", "-n", strconv.Itoa(count), "-w", "2500", ip)
	ms := rxPingReply.FindAllStringSubmatch(out, -1)
	if len(ms) == 0 {
		return PingResult{Ok: false, Detail: "无应答"}
	}
	sum := 0
	for _, m := range ms {
		v, _ := strconv.Atoi(m[1])
		sum += v
	}
	avg := sum / len(ms)
	return PingResult{Ok: true, Ms: avg, Detail: fmt.Sprintf("%d ms", avg)}
}

// TCPOpen 探测 TCP 端口。
func TCPOpen(ip string, port int, timeout time.Duration) bool {
	return winsys.TestTCP(ip, strconv.Itoa(port), timeout)
}

// HTTPResult HTTP 存活探测结果。
type HTTPResult struct {
	Ok     bool
	Code   int
	Detail string
}

// HTTPAlive 探测 HTTP 服务是否有应答（任何状态码都算“服务有应答”）。
func HTTPAlive(url string, timeout time.Duration) HTTPResult {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return HTTPResult{Ok: false, Detail: err.Error()}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode == http.StatusOK {
		return HTTPResult{Ok: true, Code: resp.StatusCode, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	return HTTPResult{Ok: true, Code: resp.StatusCode, Detail: fmt.Sprintf("HTTP %d（服务有应答）", resp.StatusCode)}
}

// FetchLockInfo 拉取 Agent /lockinfo；网络错误或非 JSON 时返回带 error 字段的对象。
func FetchLockInfo(url string, timeout time.Duration) *model.LockInfo {
	body, err := fetchBody(url, timeout)
	if err != nil {
		return &model.LockInfo{PmAgent: true, Error: err.Error(), Softwares: []model.Software{}}
	}
	var info model.LockInfo
	if jsonErr := json.Unmarshal(body, &info); jsonErr != nil {
		return &model.LockInfo{PmAgent: true, Error: "返回不是JSON: " + truncate(string(body), 200), Softwares: []model.Software{}}
	}
	if info.Softwares == nil {
		info.Softwares = []model.Software{}
	}
	return &info
}

// FetchHealth 拉取 Agent /health。
func FetchHealth(url string, timeout time.Duration) *model.Health {
	body, err := fetchBody(url, timeout)
	if err != nil {
		return nil
	}
	var h model.Health
	if json.Unmarshal(body, &h) != nil {
		return nil
	}
	return &h
}

// FetchStatus 拉取 Agent /status。
func FetchStatus(url string, timeout time.Duration) *model.Status {
	body, err := fetchBody(url, timeout)
	if err != nil {
		return nil
	}
	var st model.Status
	if json.Unmarshal(body, &st) != nil {
		return nil
	}
	return &st
}

func fetchBody(url string, timeout time.Duration) ([]byte, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
}

// AgentVerOld 判断 Agent 版本是否低于 1.4.0（旧版直接碰加密狗，会报 COM 错）。
func AgentVerOld(ver string) bool {
	if ver == "" {
		return true
	}
	parts := strings.Split(ver, ".")
	nums := make([]int, 0, 3)
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return true
		}
		nums = append(nums, n)
	}
	for len(nums) < 3 {
		nums = append(nums, 0)
	}
	cur := nums[0]*1_000_000 + nums[1]*1_000 + nums[2]
	return cur < 1*1_000_000+4*1_000
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
