package main

// Linux 上的路由操作，全部用 iproute2 的 ip 命令，且都用 replace / 先删后加，可以每轮重复执行：
// 网卡重置、ZeroTier 重启后路由被系统删掉，下一轮会自己补回。
//
// 服务器和桌面不同的地方：服务器还要接受别人连进来（SSH、网站）。把默认出口改到 ZeroTier 后，
// 回给这些连接的包也会被送去出口，SSH 立刻断。所以只要走出口（全局或分流），先加一条策略路由：
// 源地址是本机原网卡 IP 的包查 5353 号路由表，从原网卡、原网关出去——进来的连接照常回得去。

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

const (
	protectTable = "5353" // 「从原网卡回包」用的路由表和策略优先级
	protectPref  = "5353"
	ifaceMetric  = "9000" // 分流内核绑定 ZeroTier 网卡出站用的默认路由，跃点数大，平时不会被选中
)

var errNoIP = errors.New("找不到 ip 命令（iproute2），请先安装")

func ipBin() string {
	for _, p := range []string{"/usr/sbin/ip", "/sbin/ip", "/usr/bin/ip", "/bin/ip"} {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("ip"); err == nil {
		return p
	}
	return ""
}

func ipCmd(args ...string) (string, error) {
	bin := ipBin()
	if bin == "" {
		return "", errNoIP
	}
	out, err := exec.Command(bin, args...).CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		if s == "" {
			s = err.Error()
		}
		return s, fmt.Errorf("ip %s：%s", strings.Join(args, " "), s)
	}
	return s, nil
}

// origRoute 本机原来的上网出口：网关、网卡、网卡上的 IP 和网段。
type origRoute struct {
	GW, Dev, IP, Net string
}

type defRoute struct {
	GW, Dev string
	Metric  int
}

// parseDefaultRoutes 解析 `ip -4 route show default`，按跃点数从小到大。
// 行形如：default via 10.1.20.1 dev eth0 proto dhcp src 10.1.20.14 metric 100
func parseDefaultRoutes(out string) []defRoute {
	var list []defRoute
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 || f[0] != "default" || strings.Contains(ln, "linkdown") {
			continue
		}
		var r defRoute
		for i := 1; i+1 < len(f); i++ {
			switch f[i] {
			case "via":
				r.GW = f[i+1]
			case "dev":
				r.Dev = f[i+1]
			case "metric":
				r.Metric, _ = strconv.Atoi(f[i+1])
			}
		}
		if net.ParseIP(r.GW).To4() != nil && r.Dev != "" {
			list = append(list, r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Metric < list[j].Metric })
	return list
}

// isTunnelDev ZeroTier 网卡（zt 开头）和分流内核的虚拟网卡，不能当「原网卡」。
func isTunnelDev(dev string) bool {
	return strings.HasPrefix(dev, "zt") || strings.HasPrefix(dev, "XTMesh") || strings.HasPrefix(dev, "tun") || strings.HasPrefix(dev, "Meta")
}

// originalRoute 本机原来的默认出口（跳过 ZeroTier 和虚拟网卡，也跳过我们加的 9000 跃点那条）。
func originalRoute() (origRoute, error) {
	out, err := ipCmd("-4", "route", "show", "default")
	if err != nil {
		return origRoute{}, err
	}
	for _, d := range parseDefaultRoutes(out) {
		if isTunnelDev(d.Dev) {
			continue
		}
		ifc, err := net.InterfaceByName(d.Dev)
		if err != nil {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				n := &net.IPNet{IP: ipn.IP.Mask(ipn.Mask), Mask: ipn.Mask}
				return origRoute{GW: d.GW, Dev: d.Dev, IP: ipn.IP.To4().String(), Net: n.String()}, nil
			}
		}
	}
	return origRoute{}, errors.New("找不到本机原来的默认网关，没有改路由")
}

// ztDevFor 出口 IP 所在的本机 ZeroTier 网卡；顺带返回所有 ZeroTier 网段（分流时不进虚拟网卡）。
func ztDevFor(gateway string) (dev string, nets []string, err error) {
	gw := net.ParseIP(gateway).To4()
	if gw == nil {
		return "", nil, fmt.Errorf("出口地址无效：%s", gateway)
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return "", nil, err
	}
	for _, ifc := range ifs {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			if ipn.Contains(gw) {
				dev = ifc.Name
			}
			if ipn.Contains(gw) || strings.HasPrefix(ifc.Name, "zt") {
				nets = append(nets, (&net.IPNet{IP: ipn.IP.Mask(ipn.Mask), Mask: ipn.Mask}).String())
			}
		}
	}
	if dev == "" {
		return "", nil, errors.New("本机不在出口所在的网段，请确认已加入网络并已授权")
	}
	return dev, nets, nil
}

// protectInbound 源地址是原网卡 IP 的包从原网卡回去（SSH 等连进来的连接不受出口影响）。
func protectInbound(o origRoute) error {
	if _, err := ipCmd("route", "replace", "default", "via", o.GW, "dev", o.Dev, "table", protectTable); err != nil {
		return err
	}
	if _, err := ipCmd("route", "replace", o.Net, "dev", o.Dev, "src", o.IP, "table", protectTable); err != nil {
		return err
	}
	rules, _ := ipCmd("rule", "show", "pref", protectPref)
	if strings.Contains(rules, "from "+o.IP+" lookup "+protectTable) && strings.Count(rules, "\n") == 0 {
		return nil
	}
	unprotectRules()
	_, err := ipCmd("rule", "add", "from", o.IP, "lookup", protectTable, "pref", protectPref)
	return err
}

func unprotectRules() {
	for i := 0; i < 8; i++ { // 同一优先级可能被加过多条，删到没有为止
		if _, err := ipCmd("rule", "del", "pref", protectPref); err != nil {
			return
		}
	}
}

// unprotectInbound 不走出口了，撤掉策略路由。
func unprotectInbound() {
	unprotectRules()
	_, _ = ipCmd("route", "flush", "table", protectTable)
}

// hasRoute `ip route show exact <dst>` 里有没有经 gw 的那条。
func hasRoute(dst, gw string) bool {
	out, err := ipCmd("-4", "route", "show", "exact", dst)
	return err == nil && strings.Contains(out, "via "+gw+" ")
}
