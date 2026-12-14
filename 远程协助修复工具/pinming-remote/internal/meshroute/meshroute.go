// Package meshroute XT组网助手的出口路由：让本机上网流量经同一 ZeroTier 网络里的出口设备出去。
//
// 做法和 VPN 一样，不删原默认路由，而是加两条更精确的 0.0.0.0/1、128.0.0.0/1 指向出口的
// ZeroTier IP；ZeroTier 自己要连的公网地址（根服务器、各 peer 的物理地址、面板）
// 加 /32 走原网关，避免隧道把自己绕进去。路由都不加 -p，重启自动消失。
//
// 本包只做解析和「当前 → 期望」的增删计算，真正执行 route 命令由调用方传入 Runner，
// 所以可以在 Linux 上测试。
package meshroute

import (
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strconv"
	"strings"
)

// Want 期望的出口路由。
type Want struct {
	NetworkID   string   `json:"networkId"`
	ExitID      int      `json:"exitId"`
	Label       string   `json:"label"`
	Gateway     string   `json:"gateway"`     // 出口的 ZeroTier IP
	IfIndex     int      `json:"ifIndex"`     // 本机 ZeroTier 网卡
	OrigGateway string   `json:"origGateway"` // 原默认网关
	OrigIfIndex int      `json:"origIfIndex"`
	Bypass      []string `json:"bypass"` // 走原网关的公网 IPv4
}

// State 已经加到系统里的路由，落盘后用于精确撤销。
type State struct {
	Want
	Since string `json:"since"`
}

// Runner 执行一次 route 命令（参数不含 "route" 本身）。
type Runner func(args ...string) (string, error)

// splitRoutes 两条半默认路由。
var splitRoutes = [][2]string{{"0.0.0.0", "128.0.0.0"}, {"128.0.0.0", "128.0.0.0"}}

// Apply 把系统路由从 cur 调整到 want，返回新的状态。cur 为 nil 表示当前没有出口路由。
// 先加直连例外再加半默认路由，保证 ZeroTier 自己的包不会被绕进隧道。
func Apply(run Runner, cur *State, want Want, now string) (*State, error) {
	if err := want.validate(); err != nil {
		return cur, err
	}
	if cur != nil && (cur.Gateway != want.Gateway || cur.IfIndex != want.IfIndex ||
		cur.OrigGateway != want.OrigGateway || cur.OrigIfIndex != want.OrigIfIndex) {
		if err := Clear(run, cur); err != nil {
			return cur, err
		}
		cur = nil
	}
	had := map[string]bool{}
	if cur != nil {
		for _, ip := range cur.Bypass {
			had[ip] = true
		}
	}
	keep := map[string]bool{}
	for _, ip := range uniqueSorted(want.Bypass) {
		keep[ip] = true
		if had[ip] {
			continue
		}
		_, _ = run("delete", ip, "mask", "255.255.255.255")
		if out, err := run("add", ip, "mask", "255.255.255.255", want.OrigGateway, "metric", "1", "if", strconv.Itoa(want.OrigIfIndex)); err != nil {
			return cur, errors.New("添加直连例外失败：" + firstLine(out, err))
		}
	}
	if cur == nil {
		for _, r := range splitRoutes {
			_, _ = run("delete", r[0], "mask", r[1], want.Gateway)
			if out, err := run("add", r[0], "mask", r[1], want.Gateway, "metric", "1", "if", strconv.Itoa(want.IfIndex)); err != nil {
				_ = Clear(run, &State{Want: Want{Gateway: want.Gateway, Bypass: want.Bypass}})
				return nil, errors.New("添加出口路由失败：" + firstLine(out, err))
			}
		}
	}
	for ip := range had {
		if !keep[ip] {
			_, _ = run("delete", ip, "mask", "255.255.255.255")
		}
	}
	next := &State{Want: want, Since: now}
	next.Bypass = uniqueSorted(want.Bypass)
	if cur != nil && cur.Since != "" {
		next.Since = cur.Since
	}
	return next, nil
}

// Clear 撤销 cur 记下的全部路由：先撤半默认路由，再撤直连例外。
func Clear(run Runner, cur *State) error {
	if cur == nil {
		return nil
	}
	var failed []string
	for _, r := range splitRoutes {
		if cur.Gateway == "" {
			break
		}
		if out, err := run("delete", r[0], "mask", r[1], cur.Gateway); err != nil && !notFound(out) {
			failed = append(failed, r[0])
		}
	}
	for _, ip := range cur.Bypass {
		_, _ = run("delete", ip, "mask", "255.255.255.255")
	}
	if len(failed) > 0 {
		return errors.New("撤销出口路由失败：" + strings.Join(failed, ", "))
	}
	return nil
}

func (w Want) validate() error {
	if net.ParseIP(w.Gateway).To4() == nil || w.IfIndex <= 0 {
		return errors.New("出口地址或本机 ZeroTier 网卡无效")
	}
	if net.ParseIP(w.OrigGateway).To4() == nil || w.OrigIfIndex <= 0 {
		return errors.New("找不到本机原来的默认网关")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 解析
// ---------------------------------------------------------------------------

// DefaultRoute route print 里的一条默认路由。
type DefaultRoute struct {
	Gateway string
	IfaceIP string
	Metric  int
}

// ParseRoutePrint 从 `route print -4 0.0.0.0` 的输出里取活动默认路由（五列：目标 掩码 网关 接口 跃点数），
// 按跃点数从小到大。"在链路上"/"On-link" 这类非 IP 网关和永久路由段的四列行都会跳过。
func ParseRoutePrint(out string) []DefaultRoute {
	var list []DefaultRoute
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) != 5 || f[0] != "0.0.0.0" || f[1] != "0.0.0.0" {
			continue
		}
		if net.ParseIP(f[2]).To4() == nil || net.ParseIP(f[3]).To4() == nil {
			continue
		}
		m, err := strconv.Atoi(f[4])
		if err != nil {
			continue
		}
		list = append(list, DefaultRoute{Gateway: f[2], IfaceIP: f[3], Metric: m})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Metric < list[j].Metric })
	return list
}

// HasRoute 在 `route print -4` 的活动路由（五列行）里找目标、掩码、网关都一致的一条。
func HasRoute(out, dest, mask, gateway string) bool {
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) == 5 && f[0] == dest && f[1] == mask && f[2] == gateway {
			return true
		}
	}
	return false
}

// Missing 记下的出口路由是不是有被系统删掉的。休眠唤醒、网卡重置后 Windows 会清掉
// ZeroTier 网卡上的路由，后台只看记录会以为还在。out 为空（读不到路由表）时不判缺失，免得反复重加。
func Missing(out string, st *State) bool {
	if st == nil || strings.TrimSpace(out) == "" {
		return false
	}
	for _, r := range splitRoutes {
		if !HasRoute(out, r[0], r[1], st.Gateway) {
			return true
		}
	}
	for _, ip := range st.Bypass {
		if !HasRoute(out, ip, "255.255.255.255", st.OrigGateway) {
			return true
		}
	}
	return false
}

// ParseNetworks 从 `zerotier-cli listnetworks` 取已加入的网络 ID。
func ParseNetworks(out string) []string {
	var ids []string
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) >= 3 && f[0] == "200" && f[1] == "listnetworks" && isHex(f[2], 16) {
			ids = append(ids, strings.ToLower(f[2]))
		}
	}
	return ids
}

// ParsePeers 从 `zerotier-cli -j peers` 取所有 peer（含根服务器）的公网 IPv4 物理地址。
func ParsePeers(out string) []string {
	var peers []struct {
		Paths []struct {
			Address string `json:"address"`
		} `json:"paths"`
	}
	start := strings.Index(out, "[")
	if start < 0 || json.Unmarshal([]byte(out[start:]), &peers) != nil {
		return nil
	}
	var ips []string
	for _, p := range peers {
		for _, path := range p.Paths {
			host := path.Address
			if i := strings.LastIndex(host, "/"); i > 0 {
				host = host[:i]
			}
			if IsPublicIPv4(host) {
				ips = append(ips, host)
			}
		}
	}
	return uniqueSorted(ips)
}

// IsPublicIPv4 是否公网 IPv4。内网地址有更精确的本地路由，不需要例外。
func IsPublicIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s)).To4()
	if ip == nil {
		return false
	}
	return !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip[0] == 100 && ip[1]&0xc0 == 64 || ip[0] >= 240 || ip[0] == 0)
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range strings.ToLower(s) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// notFound route delete 找不到路由时的输出（中英文系统）。
func notFound(out string) bool {
	return strings.Contains(out, "找不到") || strings.Contains(strings.ToLower(out), "not found")
}

func firstLine(out string, err error) string {
	out = strings.TrimSpace(out)
	if i := strings.IndexAny(out, "\r\n"); i >= 0 {
		out = out[:i]
	}
	if out == "" && err != nil {
		out = err.Error()
	}
	return out
}
