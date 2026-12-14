package lockhost

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"

	"pinming-remote/internal/model"
	"pinming-remote/internal/session"
)

const isoLayout = "2006-01-02T15:04:05"

// BuildLockInfo 组装 /lockinfo 响应（对应 PS 版 Read-LockFromLogs +
// Get-LockInfoJson）。授权总数/到期来自读锁明文 error.log（优先 LockTool），
// 在线占用来自服务日志会话模型 + 实时 TCP 连接。
func BuildLockInfo(installDir string, onlineWindowMinutes int) model.LockInfo {
	names := SoftIDMapFromIni(installDir)
	pack := ReadLogOccupancy(installDir)
	authPack := ReadAuthFromErrorLog(installDir)
	live := LiveConnectionsCached()
	return assembleLockInfo(names, pack, authPack, live, onlineWindowMinutes, time.Now())
}

func assembleLockInfo(names map[string]string, pack LogPack, authPack *AuthInfo, live session.LiveSnapshot, onlineWindowMinutes int, now time.Time) model.LockInfo {
	auth := map[string]AuthEntry{}
	if authPack != nil {
		auth = authPack.Auth
	}
	hasAuth := len(auth) > 0

	// 锁号/硬件号：error.log 优先，日志兜底
	lockNo, hwID := pack.LockCode, pack.LockSerial
	company := ""
	if authPack != nil {
		if authPack.LockCode != "" {
			lockNo = authPack.LockCode
		}
		if authPack.Hardware != "" {
			hwID = authPack.Hardware
		}
		company = authPack.Company
	}

	var source, note, authSource, authTime string
	if hasAuth {
		authSource = authPack.Source
		source = "errorlog+service-log"
		if authSource == AuthSourceLockTool {
			source = "locktool+service-log"
		}
		note = fmt.Sprintf(`授权总数/到期来自%s明文 %s；在线=日志会话(窗口%d分钟)，匹配到实时TCP连接的机器按连接数放宽；刚关闭的软件最多滞后一个窗口期消失；实时IP见 liveOnline`, authLabel(authSource), authPack.SourcePath, onlineWindowMinutes)
		if authPack.SourcePath != "" {
			if st, err := os.Stat(authPack.SourcePath); err == nil {
				authTime = st.ModTime().Format(isoLayout)
			}
		}
	} else {
		source = "service-log"
		note = fmt.Sprintf(`在线=日志会话(窗口%d分钟)，匹配到实时TCP连接的机器按连接数放宽；刚关闭的软件最多滞后一个窗口期消失；无授权明文时总数/到期为空；实时IP见 liveOnline`, onlineWindowMinutes)
	}
	if len(pack.Files) > 0 {
		note += "："
		for i, f := range pack.Files {
			if i > 0 {
				note += ", "
			}
			note += f
		}
	}

	groups := session.OnlineGroups(pack.Events, onlineWindowMinutes, live, now)

	info := model.LockInfo{
		PmAgent:       true,
		GeneratedAt:   now.Format(isoLayout),
		Source:        source,
		LockNumber:    lockNo,
		Company:       company,
		HardwareID:    hwID,
		Note:          note,
		Softwares:     []model.Software{},
		LiveOnline:    liveToModel(live),
		SchemaVersion: 2,
		AuthSource:    authSource,
		AuthTime:      authTime,
	}

	// 授权读不到且日志也没有 → 报错（保持 PS 1.4.2 起的行为）
	if !hasAuth && len(groups) == 0 {
		info.Source = "service-log"
		info.Error = fmt.Sprintf(`日志目录 %s 里没有解析到申请Token记录，LockTool/RockTool/CommonDll 也没读到授权明文`, pack.LogDir)
		return info
	}

	modulesBySID := map[string][]model.SoftModule{}
	if authPack != nil {
		for _, m := range authPack.Modules {
			modulesBySID[m.SoftID] = append(modulesBySID[m.SoftID], m)
		}
	}

	// softId 全集 = 授权段 ∪ 日志出现，按数字排序
	sidSet := map[string]bool{}
	for k := range auth {
		sidSet[k] = true
	}
	for k := range groups {
		sidSet[k] = true
	}
	sids := make([]string, 0, len(sidSet))
	for k := range sidSet {
		sids = append(sids, k)
	}
	sort.Slice(sids, func(i, j int) bool {
		a, _ := strconv.Atoi(sids[i])
		b, _ := strconv.Atoi(sids[j])
		return a < b
	})

	var unmatched []string
	for _, sid := range sids {
		s := model.Software{
			SoftID:   sid,
			SoftName: names[sid],
			Clients:  []model.Client{},
		}
		if machines, ok := groups[sid]; ok {
			// 机器名排序保证输出稳定；used>total 也不丢会话
			mnames := make([]string, 0, len(machines))
			for m := range machines {
				mnames = append(mnames, m)
			}
			sort.Strings(mnames)
			for _, m := range mnames {
				s.Clients = append(s.Clients, model.Client{
					IP:         "",
					Machine:    m,
					LastActive: machines[m].Format(isoLayout),
				})
			}
		}
		s.Used = model.IntPtr(len(s.Clients))
		if a, ok := auth[sid]; ok {
			if t, err := strconv.Atoi(a.Total); err == nil {
				s.Total = model.IntPtr(t)
			}
			s.Expire = a.Expire
		} else if hasAuth {
			s.Unmatched = true
			unmatched = append(unmatched, sid)
		}
		if s.Total != nil && s.Used != nil {
			n := *s.Total - *s.Used
			if n < 0 {
				n = 0
			}
			s.Available = model.IntPtr(n)
		}
		if ms := modulesBySID[sid]; len(ms) > 0 {
			s.Modules = ms
		}
		info.Softwares = append(info.Softwares, s)
	}
	info.UnmatchedSessions = unmatched
	return info
}

func authLabel(src string) string {
	switch src {
	case AuthSourceLockTool:
		return "LockTool"
	case AuthSourceRockTool:
		return "RockTool"
	case AuthSourceCommonDll:
		return "CommonDll"
	default:
		return "读锁"
	}
}

func liveToModel(live session.LiveSnapshot) model.LiveOnline {
	out := model.LiveOnline{Clients: []model.LiveClient{}}
	for _, c := range live.Clients {
		ports := c.Ports
		if ports == nil {
			ports = []string{}
		}
		out.Clients = append(out.Clients, model.LiveClient{
			IP: c.IP, Machine: c.Machine, Conns: c.Conns, Ports: ports,
		})
	}
	// 输出稳定：按 IP 排序
	sort.Slice(out.Clients, func(i, j int) bool { return out.Clients[i].IP < out.Clients[j].IP })
	out.Count = len(out.Clients)
	return out
}
