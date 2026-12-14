package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/pminstall"
)

// InstalledSoftware 检测本机品茗已安装程序（只读，不改 soft_dic.cache）。
func (a *App) InstalledSoftware() pminstall.Report {
	cfg := a.GetConfig()
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	a.installMu.Lock()
	if a.installCancel != nil {
		a.installCancel()
	}
	a.installCancel = cancel
	extras := append([]string(nil), a.extraEXEs...)
	a.installMu.Unlock()
	defer func() {
		cancel()
		a.installMu.Lock()
		a.installCancel = nil
		a.installMu.Unlock()
	}()

	r := pminstall.Inspect(ctx, pminstall.Options{
		Hint:        cfg.PMBoxPath,
		ExtraEXEs:   extras,
		ScanTimeout: 12 * time.Second,
	})
	a.installMu.Lock()
	a.lastInstall = r
	a.installMu.Unlock()
	return r
}

// CancelInstallScan 取消正在进行的定点目录扫描。
func (a *App) CancelInstallScan() string {
	a.installMu.Lock()
	c := a.installCancel
	a.installMu.Unlock()
	if c == nil {
		return "当前没有正在进行的扫描"
	}
	c()
	return "已请求取消扫描"
}

// OpenPMBox 启动本机已定位的品茗盒子+。
func (a *App) OpenPMBox() string {
	if runtime.GOOS != "windows" {
		return "仅 Windows 可打开品茗盒子+"
	}
	cfg := a.GetConfig()
	exe := pminstall.FindBox(cfg.PMBoxPath)
	if exe == "" || !fileIsExe(exe) {
		if cfg.PMBoxPath != "" && fileIsExe(cfg.PMBoxPath) {
			exe = cfg.PMBoxPath
		}
	}
	if exe == "" {
		return "未找到 PMBox.exe。可点「手动添加」选中它，或先安装品茗盒子+。"
	}
	return startExe(exe)
}

// OpenInstallDir 在资源管理器中选中主程序。
func (a *App) OpenInstallDir(exePath string) string {
	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "" || exePath == "." {
		return "路径为空"
	}
	if runtime.GOOS != "windows" {
		return "仅 Windows 可打开目录"
	}
	dir := filepath.Dir(exePath)
	if st, err := os.Stat(exePath); err == nil && !st.IsDir() {
		cmd := exec.Command("explorer", "/select,", exePath)
		if err := cmd.Start(); err != nil {
			return "打开目录失败: " + err.Error()
		}
		return "已打开安装目录"
	}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		cmd := exec.Command("explorer", dir)
		if err := cmd.Start(); err != nil {
			return "打开目录失败: " + err.Error()
		}
		return "主程序不在，已打开所在目录"
	}
	return "目录不存在"
}

// LaunchInstalled 启动已验证存在的主程序。路径失效时拒绝。
func (a *App) LaunchInstalled(exePath string) string {
	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if !strings.EqualFold(filepath.Ext(exePath), ".exe") {
		return "只能启动 exe 程序"
	}
	base := strings.ToLower(filepath.Base(exePath))
	if base == "pmbox.exe" || base == "pmnet.exe" || base == "locktool.exe" || base == "readlock.exe" {
		return "该程序不在业务软件启动范围内"
	}
	if !fileIsExe(exePath) {
		return "主程序不存在，无法启动"
	}
	if runtime.GOOS != "windows" {
		return "仅 Windows 可启动程序"
	}
	return startExe(exePath)
}

// PickInstalledExe 手动选择 EXE：PMBox.exe 记入配置，业务主程序纳入下次检测。
func (a *App) PickInstalledExe() string {
	f, err := wailsrt.OpenFileDialog(a.ctx, wailsrt.OpenDialogOptions{
		Title: "选择品茗主程序或 PMBox.exe",
		Filters: []wailsrt.FileFilter{
			{DisplayName: "可执行文件 (*.exe)", Pattern: "*.exe"},
		},
	})
	if err != nil || f == "" {
		return "已取消"
	}
	if !fileIsExe(f) {
		return "所选文件不存在"
	}
	if strings.EqualFold(filepath.Base(f), "PMBox.exe") {
		cfg := a.GetConfig()
		cfg.PMBoxPath = f
		a.SaveConfig(cfg)
		return "已记住品茗盒子+ 路径，请重新检测"
	}
	a.installMu.Lock()
	defer a.installMu.Unlock()
	for _, p := range a.extraEXEs {
		if strings.EqualFold(p, f) {
			return "该程序已在检测列表中，请重新检测"
		}
	}
	a.extraEXEs = append(a.extraEXEs, f)
	return "已加入检测列表，请重新检测"
}

func fileIsExe(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func startExe(exe string) string {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return "启动失败: " + err.Error()
	}
	return "已启动 " + filepath.Base(exe)
}
