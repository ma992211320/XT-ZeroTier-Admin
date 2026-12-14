//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/update"
)

// A beta build pins this value through the linker.
var xtBoxUpdateChannel = "stable"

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
	info, err := update.CheckXTBox(apiBase, xtBoxUpdateChannel, AppVersion, 8*time.Second)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if info != nil {
		r.Available, r.Version, r.SizeMB = true, info.Version, float64(info.Size)/1024/1024
	}
	return r
}

// DoUpdate 等待安装器。安装器在准备完毕后关闭盒子，并负责重新打开。
func (a *App) DoUpdate() string {
	// 下载中、排队中的软件也算：更新盒子会退出程序，把它们打断
	if a.anyBusy() || !a.opMu.TryLock() {
		return "正在安装或卸载软件，请等它完成再更新盒子"
	}
	defer a.opMu.Unlock()
	info, err := update.CheckXTBox(apiBase, xtBoxUpdateChannel, AppVersion, 8*time.Second)
	if err != nil {
		return "检查更新失败：" + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}
	exe, err := os.Executable()
	if err != nil {
		return "无法确定 XT盒子安装位置：" + err.Error()
	}
	path, err := update.Download(info, os.TempDir(), 10*time.Minute, progress)
	if err != nil {
		return "下载失败：" + err.Error()
	}
	// Inno Setup 的启动程序自行请求 UAC，保留原用户身份以便更新后重新打开。
	cmd := exec.Command(path, "/SILENT", "/NORESTART", "/RESTARTEXITCODE=3010", "/XTUPDATE=1", "/DIR="+filepath.Dir(exe))
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 3010 {
			return "更新已安装，请重启 Windows 后打开 XT盒子。"
		}
		return fmt.Sprintf("更新未完成：%v。可在 %%TEMP%% 中查看 Setup Log 安装日志。", err)
	}
	return ""
}

func (a *App) Version() string { return AppVersion }

// UpdateChannel is the build's own update channel, independent of app settings.
func (a *App) UpdateChannel() string { return xtBoxUpdateChannel }

func displayBoxVersion() string {
	if xtBoxUpdateChannel == "beta" {
		return "cs-v" + AppVersion
	}
	return "v" + AppVersion
}
