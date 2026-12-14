package main

// 后台检查（XTLockHelper.exe --watch）：安装时登记为「登录时以最高权限运行」的计划任务，
// 不开窗口，每 30 分钟问一次服务器本机还能不能用。已到期、或账号换到了别的电脑，
// 就自动把本机改过的配置恢复回去：去掉锁主机地址、退出品茗网络锁网络（不卸载任何软件）。
// 连不上服务器时按上次记下的截止时间判断。

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/winsys"
	"pinming-remote/internal/ztsetup"
)

const (
	watchFirstDelay = 2 * time.Minute // 刚登录时网络、ZeroTier 服务可能还没起来
	watchInterval   = 30 * time.Minute
	// watchTaskName 计划任务名（安装包创建，卸载时删除）。
	watchTaskName = "XTLockHelperWatch"
)

func runWatch() {
	name, _ := windows.UTF16PtrFromString(`Local\XTLockHelperWatch`)
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		return
	}
	if h != 0 {
		defer windows.CloseHandle(h)
	}
	// 后台检查以最高权限运行（装完或升级完立即跑一次），顺手缓存 ZeroTier 的 authtoken，
	// 窗口那边是普通权限，要靠它才能查到入网状态
	winsys.SaveZeroTierToken()
	time.Sleep(watchFirstDelay)
	for {
		watchOnce(&App{})
		time.Sleep(watchInterval)
	}
}

func watchOnce(a *App) {
	expired, why := leaseEnded(a)
	if !expired {
		return
	}
	plan := a.RestorePlan()
	var items []restoreItem
	var skipped int
	for _, it := range plan.Items {
		switch it.Kind {
		case itemBoxConfig, itemProdConfig:
			if it.Running {
				skipped++ // 软件开着时不改它的配置，下一轮再试
				continue
			}
			items = append(items, it)
		case itemLeave:
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return
	}
	_, err := restoreItems(items)
	a.editState(func(s *installState) { s.Paused = true })
	msg := fmt.Sprintf("%s，自动恢复 %d 项", why, len(items))
	if skipped > 0 {
		msg += fmt.Sprintf("，%d 项软件正在运行，下次再试", skipped)
	}
	if err != nil {
		msg += "；" + err.Error()
	}
	watchLog(msg)
}

// leaseEnded 本机是否已不能用：能连上服务器以服务器为准，否则看上次记下的截止时间。
func leaseEnded(a *App) (bool, string) {
	if token := loadToken(); token != "" {
		st := ztsetup.Query(lockNetwork)
		s, err := fetchLease(token, st.NodeID, true)
		if err == nil {
			a.rememberLease(s.Lease)
			switch {
			case s.Lease.Active:
				return false, ""
			case s.Lease.Bound == "other":
				return true, "账号已在另一台电脑使用"
			default:
				return true, "网络锁已到期"
			}
		}
	}
	until := loadState().LeaseUntil
	if until == leaseExpired {
		return true, "网络锁已到期（离线判断）"
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", until, time.Local); err == nil && time.Now().After(t) {
		return true, "网络锁已到期（离线判断）"
	}
	return false, ""
}

func watchLog(msg string) {
	_ = os.MkdirAll(dataDir(), 0700)
	f, err := os.OpenFile(filepath.Join(dataDir(), "watch.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}
