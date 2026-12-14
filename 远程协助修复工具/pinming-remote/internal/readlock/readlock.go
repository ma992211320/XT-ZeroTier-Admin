// Package readlock 解析协助端本机官方读锁工具写出的明文日志
// （优先 Tools\LockTool\error.log，兼容 RockTool\error.log），
// 拿授权总数/到期日，并合并进 Agent 返回的数据。
//
// 背景（已实锤）：锁主机服务日志只有“谁在用”，没有授权总数和到期日。
// 全量授权由 LockTool.exe 写入明文；本包只读日志，不调用加密读锁接口。
package readlock

import (
	"os"
	"sort"
	"strconv"
	"sync"

	"pinming-remote/internal/lockhost"
	"pinming-remote/internal/model"
	"pinming-remote/internal/pmpath"
)

// LocalAuth 本机读锁明文的解析结果。
type LocalAuth struct {
	Path     string
	Time     string // 日志文件修改时间 yyyy-MM-dd HH:mm
	LockCode string
	Hardware string
	Company  string
	Source   string
	Auth     map[string]lockhost.AuthEntry
	Modules  []model.SoftModule
}

var (
	markMu sync.Mutex
	mark   lockhost.LogCursor
)

// FindLog 定位本机读锁明文：hint → LockTool\error.log → RockTool\error.log。
func FindLog(hint string) string {
	return pmpath.FindAuthLog(hint)
}

// FindReadLockExe 定位读锁工具（LockTool.exe 优先，找不到再 ReadLock.exe）。
func FindReadLockExe(hint, nearLog string) string {
	return pmpath.FindReadLockExe(hint, nearLog)
}

// MarkBeforeRefresh 启动 LockTool 前记下当前明文 size/mtime，回来后只读新增。
func MarkBeforeRefresh(hint string) lockhost.LogCursor {
	cur := lockhost.StatLog(FindLog(hint))
	markMu.Lock()
	mark = cur
	markMu.Unlock()
	return cur
}

func takeMark() lockhost.LogCursor {
	markMu.Lock()
	defer markMu.Unlock()
	return mark
}

// Read 读取并解析本机读锁明文；hint 为手动配置的路径（可空，自动定位）。
// 若刚启动过 LockTool（有 MarkBeforeRefresh），优先增量读；失败再读文件尾部最新一条。
func Read(hint string) *LocalAuth {
	path := FindLog(hint)
	if path == "" {
		return nil
	}
	prev := takeMark()
	var info *lockhost.AuthInfo
	if prev.Path != "" {
		info = lockhost.ReadAuthIncremental(path, prev)
	}
	if info == nil || len(info.Auth) == 0 {
		info = lockhost.ReadAuthFromPath(path)
	}
	if info == nil || len(info.Auth) == 0 {
		return nil
	}
	mtime := ""
	if st, err := os.Stat(path); err == nil {
		mtime = st.ModTime().Format("2006-01-02 15:04")
	}
	return &LocalAuth{
		Path:     path,
		Time:     mtime,
		LockCode: info.LockCode,
		Hardware: info.Hardware,
		Company:  info.Company,
		Source:   info.Source,
		Auth:     info.Auth,
		Modules:  info.Modules,
	}
}

// MergeInto 把本机读锁明文的 总数/到期 合并进 Agent 返回的 softwares：
// Agent 缺什么补什么；授权里有、日志里没出现过的软件补一行 used=0
// （和官方面板一样全量列出）。hint 为手动配置的路径（可空）。
// 返回使用的本机明文信息，没有则返回 nil。
func MergeInto(info *model.LockInfo, hint string) *LocalAuth {
	if info == nil {
		return nil
	}
	la := Read(hint)
	if la == nil {
		fillAvailable(info)
		return nil
	}
	if info.SchemaVersion == 0 {
		info.SchemaVersion = 2
	}
	if la.Company != "" && info.Company == "" {
		info.Company = la.Company
	}
	if la.LockCode != "" && info.LockNumber == "" {
		info.LockNumber = la.LockCode
	}
	if la.Hardware != "" && info.HardwareID == "" {
		info.HardwareID = la.Hardware
	}
	if la.Source != "" {
		info.AuthSource = la.Source
		info.AuthTime = la.Time
	}

	index := map[string]int{}
	for i := range info.Softwares {
		index[info.Softwares[i].SoftID] = i
	}
	for sid, a := range la.Auth {
		if i, ok := index[sid]; ok {
			s := &info.Softwares[i]
			if s.Total == nil {
				if t, err := strconv.Atoi(a.Total); err == nil {
					s.Total = model.IntPtr(t)
				}
			}
			if s.Expire == "" {
				s.Expire = a.Expire
			}
			s.Unmatched = false
		} else {
			row := model.Software{
				SoftID:  sid,
				Used:    model.IntPtr(0),
				Expire:  a.Expire,
				Clients: []model.Client{},
			}
			if t, err := strconv.Atoi(a.Total); err == nil {
				row.Total = model.IntPtr(t)
			}
			info.Softwares = append(info.Softwares, row)
		}
	}
	attachModules(info, la.Modules)
	sort.Slice(info.Softwares, func(i, j int) bool {
		a, _ := strconv.Atoi(info.Softwares[i].SoftID)
		b, _ := strconv.Atoi(info.Softwares[j].SoftID)
		return a < b
	})
	fillAvailable(info)
	rebuildUnmatched(info, la.Auth)
	// 本机明文已经补出授权项：清掉 Agent 的「没读到明文」错误，
	// 否则检测日志仍走错误分支，授权树和日志各说各话。
	if len(la.Auth) > 0 {
		info.Error = ""
	}
	return la
}

func attachModules(info *model.LockInfo, modules []model.SoftModule) {
	if len(modules) == 0 {
		return
	}
	by := map[string][]model.SoftModule{}
	for _, m := range modules {
		by[m.SoftID] = append(by[m.SoftID], m)
	}
	for i := range info.Softwares {
		if len(info.Softwares[i].Modules) == 0 {
			info.Softwares[i].Modules = by[info.Softwares[i].SoftID]
		}
	}
}

func fillAvailable(info *model.LockInfo) {
	if info == nil {
		return
	}
	for i := range info.Softwares {
		s := &info.Softwares[i]
		if s.Total == nil || s.Used == nil {
			continue
		}
		n := *s.Total - *s.Used
		if n < 0 {
			n = 0
		}
		s.Available = model.IntPtr(n)
	}
}

func rebuildUnmatched(info *model.LockInfo, auth map[string]lockhost.AuthEntry) {
	if len(auth) == 0 {
		return
	}
	var unmatched []string
	for i := range info.Softwares {
		sid := info.Softwares[i].SoftID
		if _, ok := auth[sid]; ok {
			info.Softwares[i].Unmatched = false
			continue
		}
		info.Softwares[i].Unmatched = true
		unmatched = append(unmatched, sid)
	}
	info.UnmatchedSessions = unmatched
}
