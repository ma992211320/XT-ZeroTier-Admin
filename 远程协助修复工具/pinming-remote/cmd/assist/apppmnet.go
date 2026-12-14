package main

// 本机品茗盒子 PmNet / jencli.ini 检测与备份修复。

import (
	"os"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/pmnet"
)

func (a *App) pmExpected() pmnet.Expected {
	cfg := a.GetConfig()
	return pmnet.Expected{Host: cfg.HostIP, Port: cfg.LockPort}
}

func (a *App) pmHint() string {
	return a.GetConfig().ReadLockPath
}

// PmNetStatus 本机网络锁客户端设置。
func (a *App) PmNetStatus() pmnet.Report {
	return pmnet.Inspect(a.pmHint(), a.pmExpected(), 3*time.Second)
}

// PmNetPreview 修复前确认文案。
func (a *App) PmNetPreview() string {
	return pmnet.Preview(a.pmHint(), a.pmExpected())
}

// PmNetRepair 备份后只改目标键。PmNet 在跑则拒绝；权限不足时弹一次 UAC。
func (a *App) PmNetRepair() string {
	exp := a.pmExpected()
	hint := a.pmHint()
	msg, err := pmnet.Repair(hint, exp)
	if err != nil && isDenied(err) && !elevate.IsElevated() {
		res, e2 := elevate.Run(pmnet.TaskRepair, []string{hint, exp.Host, strconv.Itoa(exp.Port)}, 2*time.Minute)
		if e2 != nil {
			return "失败：" + e2.Error()
		}
		if !res.Ok {
			return "失败：" + res.Message
		}
		return res.Message
	}
	if err != nil {
		return "失败：" + err.Error()
	}
	return msg
}

func isDenied(err error) bool {
	if err == nil {
		return false
	}
	if os.IsPermission(err) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "access is denied") || strings.Contains(s, "permission denied") ||
		strings.Contains(s, "denied")
}
