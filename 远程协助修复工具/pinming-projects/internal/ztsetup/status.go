package ztsetup

import (
	"strings"

	"pinming-projects/internal/winsys"
)

// 连接框用的本机 ZeroTier 阶段。自动查找失败不能当成未安装。
const (
	PhaseMissing  = "missing"
	PhaseNeedJoin = "need-join"
	PhaseWaiting  = "waiting"
	PhaseReady    = "ready"
)

// Status 本机 ZeroTier 相对目标网络的状态。
type Status struct {
	Installed  bool     `json:"installed"`
	Joined     bool     `json:"joined"`
	Authorized bool     `json:"authorized"`
	Phase      string   `json:"phase"`
	NetworkID  string   `json:"networkId"`
	NetStatus  string   `json:"netStatus"`
	IPs        []string `json:"ips"`
	Hint       string   `json:"hint"`
}

var netStat = []string{"OK", "ACCESS_DENIED", "REQUESTING_CONFIGURATION", "NOT_FOUND", "PORT_ERROR", "AUTHENTICATION_REQUIRED"}

// Query 查本机 ZeroTier。nwid 空则只根据是否已装、有没有受管 IP 判定。
func Query(nwid string) Status {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	s := Status{NetworkID: nwid}
	_, svcFound := winsys.ServiceStatus(ServiceName)
	s.Installed = svcFound || winsys.ZeroTierInstalled()
	for _, ad := range winsys.ZeroTierAddrs() {
		s.IPs = append(s.IPs, ad.IP.String())
	}
	if nwid != "" {
		for _, ln := range strings.Split(winsys.RunZeroTierCli("listnetworks"), "\n") {
			ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
			if strings.Contains(ln, "<nwid>") || !strings.Contains(strings.ToLower(ln), nwid) {
				continue
			}
			s.Joined = true
			s.NetStatus = parseNetStatus(ln)
		}
	} else if s.Installed && len(s.IPs) == 0 {
		for _, ln := range strings.Split(winsys.RunZeroTierCli("listnetworks"), "\n") {
			st := parseNetStatus(ln)
			if isWaitingStatus(st) {
				s.Joined = true
				s.NetStatus = st
				break
			}
		}
	}
	s.Authorized = len(s.IPs) > 0
	s.Phase = Classify(s.Installed, s.Authorized, s.Joined, s.NetStatus)
	s.Hint = hintFor(s)
	return s
}

// Classify 由可测的布尔量推出阶段。
func Classify(installed, hasIP, joined bool, netStatus string) string {
	if !installed {
		return PhaseMissing
	}
	if hasIP {
		return PhaseReady
	}
	if joined || isWaitingStatus(netStatus) {
		return PhaseWaiting
	}
	return PhaseNeedJoin
}

func isWaitingStatus(st string) bool {
	return st == "ACCESS_DENIED" || st == "REQUESTING_CONFIGURATION" || st == "AUTHENTICATION_REQUIRED"
}

func parseNetStatus(line string) string {
	for _, f := range strings.Fields(line) {
		for _, want := range netStat {
			if f == want {
				return f
			}
		}
	}
	return ""
}

func hintFor(s Status) string {
	switch s.Phase {
	case PhaseMissing:
		return "本机未安装 ZeroTier。可先填 16 位网络 ID，一次确认管理员权限即可安装并加入。"
	case PhaseNeedJoin:
		return "已安装 ZeroTier，但还没加入网络。请填写 16 位网络 ID 后加入。"
	case PhaseWaiting:
		return "已加入网络，正在等待本站或管理员在 ZeroTier 里放行本机节点。有虚拟网 IP 后才能查找和连接储存端。"
	default:
		if len(s.IPs) > 0 {
			return "本机 ZeroTier 地址：" + strings.Join(s.IPs, "、")
		}
		return "ZeroTier 已就绪，可以查找或填写储存端 IP。"
	}
}
