package main

// 自动更新：启动时查本站清单（/api/assist/latest?app=lockhelper），有新版就提示；
// 点更新后下载新安装包、校验 sha256，弹一次 UAC 以 /SILENT 运行安装向导（不再询问、沿用原位置），装完自动重新打开。

import (
	"os"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/update"
)

// UpdateInfo CheckUpdate 的返回体。Available=false 且 Error 为空表示已是最新。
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
	info, err := update.CheckAppAuth(apiBase, "lockhelper", AppVersion, 8*time.Second)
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
	info, err := update.CheckAppAuth(apiBase, "lockhelper", AppVersion, 8*time.Second)
	if err != nil {
		return "检查更新失败：" + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}
	// 安装包受下载门槛管：带本助手登录的令牌下载
	a.mu.Lock()
	token := a.token
	a.mu.Unlock()
	path, err := update.DownloadAuth(info, token, os.TempDir(), 10*time.Minute, progress)
	if err != nil {
		return "下载失败：" + err.Error()
	}
	if err := elevate.Launch(path, []string{"/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART"}); err != nil {
		return "启动安装程序失败：" + err.Error()
	}
	runtime.Quit(a.ctx)
	return ""
}
