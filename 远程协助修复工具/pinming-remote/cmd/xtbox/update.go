//go:build windows

package main

// 盒子自己的更新：查 /api/assist/latest?app=xtbox，下载校验后弹一次 UAC 以 /SILENT 运行安装向导，装完自动重新打开。

import (
	"os"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/update"
)

type UpdateInfo struct {
	Available bool    `json:"available"`
	Current   string  `json:"current"`
	Version   string  `json:"version"`
	SizeMB    float64 `json:"sizeMb"`
	Error     string  `json:"error"`
}

func (a *App) CheckUpdate() UpdateInfo {
	r := UpdateInfo{Current: AppVersion}
	if AppVersion == "dev" {
		return r
	}
	info, err := update.CheckApp(apiBase, "xtbox", AppVersion, 8*time.Second)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if info != nil {
		r.Available, r.Version, r.SizeMB = true, info.Version, float64(info.Size)/1024/1024
	}
	return r
}

// DoUpdate 成功时程序退出，由安装包装完后重新打开；返回值只在失败时有内容。
func (a *App) DoUpdate() string {
	// 下载中、排队中的软件也算：更新盒子会退出程序，把它们打断
	if a.anyBusy() || !a.opMu.TryLock() {
		return "正在安装或卸载软件，请等它完成再更新盒子"
	}
	defer a.opMu.Unlock()
	info, err := update.CheckApp(apiBase, "xtbox", AppVersion, 8*time.Second)
	if err != nil {
		return "检查更新失败：" + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}
	path, err := update.Download(info, os.TempDir(), 10*time.Minute, progress)
	if err != nil {
		return "下载失败：" + err.Error()
	}
	if err := elevate.Launch(path, []string{"/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART"}); err != nil {
		return "启动安装程序失败：" + err.Error()
	}
	runtime.Quit(a.ctx)
	return ""
}

func (a *App) Version() string { return AppVersion }
