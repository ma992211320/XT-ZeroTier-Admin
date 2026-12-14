package main

// 自动更新的前端绑定。
// 形态判断：exe 同目录有 Inno 的 unins000.exe 就是安装版，否则绿色版。
//   安装版：下载新 Setup 到 %TEMP%，静默升级（AppId 固定，原地覆盖），本程序退出。
//   绿色版：Windows 允许重命名运行中的 exe——自身改成 .old，新 exe 顶上原路径，
//           拉起新进程后退出；下次启动清掉残留 .old。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/update"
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

// updateChannel 安装版 "setup"，绿色版 "portable"。
func updateChannel() string {
	exe, err := os.Executable()
	if err == nil {
		if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "unins000.exe")); err == nil {
			return "setup"
		}
	}
	return "portable"
}

// CheckUpdate 查询面板是否有新版本（不下载）。
func (a *App) CheckUpdate() UpdateCheck {
	cfg := a.GetConfig()
	ch := updateChannel()
	r := UpdateCheck{Current: AppVersion, Channel: ch}

	info, err := update.Check(cfg.ApiBase, ch, AppVersion, 5*time.Second)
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

// DoUpdate 下载并安装新版。成功时程序自行退出/重启，返回值只在失败时给前端显示。
func (a *App) DoUpdate() string {
	cfg := a.GetConfig()
	ch := updateChannel()

	info, err := update.Check(cfg.ApiBase, ch, AppVersion, 5*time.Second)
	if err != nil {
		return "检查更新失败: " + err.Error()
	}
	if info == nil {
		return "当前已是最新版本"
	}

	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "update:progress", map[string]int64{"done": done, "total": total})
	}

	if ch == "setup" {
		path, err := update.Download(info, os.TempDir(), 10*time.Minute, progress)
		if err != nil {
			return "下载失败: " + err.Error()
		}
		// 静默升级：原地覆盖，保留快捷方式与卸载项。安装包要求管理员，
		// 必须经 ShellExecute 弹 UAC，exec.Command 在未提权时会直接失败。
		if err := elevate.Launch(path, []string{"/SILENT", "/NORESTART"}); err != nil {
			return "启动安装程序失败: " + err.Error()
		}
		runtime.Quit(a.ctx)
		return ""
	}

	// 绿色版：下载到 exe 同目录，自替换
	exe, err := os.Executable()
	if err != nil {
		return "定位当前程序失败: " + err.Error()
	}
	dir := filepath.Dir(exe)
	newPath, err := update.Download(info, dir, 10*time.Minute, progress)
	if err != nil {
		return "下载失败: " + err.Error()
	}
	if strings.EqualFold(newPath, exe) {
		// 下载文件名恰好与自身相同（理论不该发生：发布名带版本号），保守起见不替换
		return "更新包文件名与当前程序冲突，请手动到面板下载"
	}

	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(newPath)
		return "替换失败（无法重命名当前程序）: " + err.Error()
	}
	if err := os.Rename(newPath, exe); err != nil {
		// 尽力回滚
		_ = os.Rename(old, exe)
		return "替换失败（无法写入新程序）: " + err.Error()
	}
	if err := exec.Command(exe).Start(); err != nil {
		return fmt.Sprintf("新版本已就位，但自动重启失败（%s），请手动重新打开", err)
	}
	runtime.Quit(a.ctx)
	return ""
}

// cleanupOldExe 启动时清理绿色版自替换留下的 .old 文件（旧进程可能刚退出，失败忽略）。
func cleanupOldExe() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "*.exe.old"))
	for _, m := range matches {
		_ = os.Remove(m)
	}
}
