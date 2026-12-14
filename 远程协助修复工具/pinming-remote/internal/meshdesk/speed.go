package meshdesk

// 窗口里的实时速度：走出口时，本机上网流量都经出口所在的 ZeroTier 网卡，
// 每秒读一次这块网卡的收发字节数算速度（含同网络互访，量很小）。
// 读计数不需要管理员权限，窗口自己读，不经后台。

import (
	"net"
	"time"

	"golang.org/x/sys/windows"
)

// Speed 字节/秒；Active 为 false 表示没走出口，不显示速度。
type Speed struct {
	Active bool    `json:"active"`
	Up     float64 `json:"up"`
	Down   float64 `json:"down"`
}

type speedSample struct {
	idx     int
	in, out uint64
	at      time.Time
}

func (a *App) Speed() Speed {
	st := loadStatus()
	if !st.Active {
		a.mu.Lock()
		a.lastSpeed = nil
		a.mu.Unlock()
		return Speed{}
	}
	idx := ifIndexFor(st.Gateway)
	if idx == 0 {
		return Speed{Active: true}
	}
	row := windows.MibIfRow2{InterfaceIndex: uint32(idx)}
	if windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row) != nil {
		return Speed{Active: true}
	}
	now := speedSample{idx: idx, in: row.InOctets, out: row.OutOctets, at: time.Now()}
	a.mu.Lock()
	prev := a.lastSpeed
	a.lastSpeed = &now
	a.mu.Unlock()
	out := Speed{Active: true}
	// 第一次读、换了网卡或计数回绕时先不出数，下一秒再算
	if prev == nil || prev.idx != idx || now.in < prev.in || now.out < prev.out {
		return out
	}
	if secs := now.at.Sub(prev.at).Seconds(); secs > 0.2 {
		out.Up = float64(now.out-prev.out) / secs
		out.Down = float64(now.in-prev.in) / secs
	}
	return out
}

// ifIndexFor 本机哪块网卡和出口在同一网段。
func ifIndexFor(gateway string) int {
	gw := net.ParseIP(gateway).To4()
	if gw == nil {
		return 0
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return 0
	}
	for _, ifc := range ifs {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && ipn.Contains(gw) {
				return ifc.Index
			}
		}
	}
	return 0
}
