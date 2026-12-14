package main

// 自动更新的前端绑定。
// 形态判断：exe 同目录有 Inno 的 unins000.exe 就是安装版，否则绿色版。
//   安装版：下载新 Setup 到 %TEMP%，静默升级。安装包自己停服务、覆盖、再拉起。
//   绿色版：先下载，再停服务，自替换 exe，拉起服务并重启设置界面。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/license"
	"pinming-projects/internal/update"
)

// UpdateCheck CheckUpdate 的返回体。Available=false 且 Error 为空表示已是最新。
type UpdateCheck struct {
	Available   bool    `json:"available"`
	Current     string  `json:"current"`
	Version     string  `json:"version"`
	SizeMB      float64 `json:"sizeMb"`
	PublishedAt string  `json:"publishedAt"`
	Channel     string  `json:"channel"`
	Error       string  `json:"error"`
}

// Version 当前版本号，界面页脚显示用。
func (a *App) Version() string { return AppVersion }

// CheckUpdate 查询面板是否有新版本（不下载）。
func (a *App) CheckUpdate() UpdateCheck {
	ch := update.DetectEdition()
	r := UpdateCheck{Current: AppVersion, Channel: ch}
	info, err := update.Check("", update.ChannelStorage, ch, AppVersion, 5*time.Second)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if info == nil {
		return r
	}
	r.Available = true
	r.Version = info.Version
	r.SizeMB = float64(info.Size) / 1024 / 1024
	r.PublishedAt = info.PublishedAt
	return r
}

// DoUpdate 下载并安装新版。成功时界面自行退出，返回值只在失败时给前端显示。
func (a *App) DoUpdate() string {
	ch := update.DetectEdition()
	info, err := update.Resolve("", update.ChannelStorage, ch, AppVersion, 5*time.Second, 30*time.Minute)
	if err != nil {
		return "检查更新失败: " + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}

	progress := func(done, total int64) {
		wruntime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}

	if ch == update.EditionSetup {
		path, err := update.DownloadWith(info, a.licenseHeader(), os.TempDir(), 10*time.Minute, progress)
		if err != nil {
			return "下载失败: " + err.Error()
		}
		if err := exec.Command(path, "/SILENT", "/NORESTART").Start(); err != nil {
			return "启动安装程序失败: " + err.Error()
		}
		wruntime.Quit(a.ctx)
		return ""
	}

	exe, err := os.Executable()
	if err != nil {
		return "定位当前程序失败: " + err.Error()
	}
	path, err := update.DownloadWith(info, a.licenseHeader(), filepath.Dir(exe), 10*time.Minute, progress)
	if err != nil {
		return "下载失败: " + err.Error()
	}

	wasRunning := serviceState() == "运行中"
	if err := stopServiceWait(); err != nil {
		os.Remove(path)
		return "停止服务失败: " + err.Error()
	}

	if _, err := update.ApplyPortable(path); err != nil {
		if wasRunning {
			_ = startService()
		}
		return err.Error()
	}
	if err := update.WriteReopenMark(exe); err != nil {
		// 标记失败不挡更新，服务兜底会看 .old
		_ = err
	}

	if wasRunning {
		if err := startService(); err != nil {
			_ = update.RollbackPortable(exe)
			_ = startService()
			return "新版本已就位，但服务未能启动，已回滚: " + err.Error()
		}
	}
	if err := update.RestartSelf(exe); err != nil {
		return fmt.Sprintf("新版本已就位，但自动重启失败（%s），请手动重新打开", err)
	}
	update.ForceExitAfter(15 * time.Second)
	wruntime.Quit(a.ctx)
	return ""
}

// licenseHeader 储存端安装包受下载门槛管，界面手动更新也要带本机授权，和服务自动升级一样。
func (a *App) licenseHeader() map[string]string {
	f, err := license.Load(a.bs.Root)
	if err != nil || f == nil || f.RefreshToken == "" || f.InstallID == "" {
		return nil
	}
	return map[string]string{"X-Storaged-Install": f.InstallID, "X-Storaged-Refresh": f.RefreshToken}
}
