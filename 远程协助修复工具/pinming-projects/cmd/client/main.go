// PinmingProjectsClient —— XT项目管理 用户端。
//
// 装在成员电脑上：自动找到同一 ZeroTier 网络里的储存端，经管理员批准后
// 就能按共享 → 项目 → 分类三层浏览、上传、下载文件。
package main

import (
	"embed"
	"fmt"
	"os"
	_ "pinming-projects/internal/legal" // 版权声明编进程序

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailswin "github.com/wailsapp/wails/v2/pkg/options/windows"

	"pinming-projects/internal/elevate"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winplace"
	"pinming-projects/internal/wintray"
	"pinming-projects/internal/winui"
	"pinming-projects/internal/ztsetup"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if t := elevate.ParseArgs(os.Args); t != nil {
		if !ztsetup.HandleElevated(t) && !winplace.HandleElevated(t) {
			_ = elevate.WriteResult(t.ResultPath, false, "未知的管理员任务: "+t.Name)
		}
		return
	}
	// 卸载程序调用：删掉本程序在「此电脑 → 网络位置」里建的入口（只动带标记的）。
	if len(os.Args) > 1 && os.Args[1] == "--uninstall-cleanup" {
		_ = winplace.RemoveOurs()
		return
	}

	logPath := winui.ClientLogPath()
	title := "XT项目管理 · 用户端"
	update.SetLogger(func(msg string) { winui.AppendLog(logPath, msg) })
	if pid := update.ParseWaitPID(os.Args); pid > 0 {
		winui.AppendLog(logPath, fmt.Sprintf("更新重启：等待旧进程 %d", pid))
		update.WaitForPredecessor(pid, update.MutexClient)
	}
	winui.AppendLog(logPath, "界面启动 v"+AppVersion)
	cleanConnectionLogs()
	pmclient.AppVersion = AppVersion
	update.CleanupOldExe()

	if !winui.EnsureWebView2(title, logPath) {
		return
	}

	cfg, err := pmclient.LoadConfig()
	if err != nil {
		winui.ReportError(title, logPath, fmt.Sprintf("读配置失败: %v", err))
		return
	}
	app := NewApp(cfg)
	startHidden := wintray.HasTrayFlag(os.Args)
	app.initWindow(startHidden)

	err = wails.Run(&options.App{
		Title:            "XT项目管理 · 用户端 v" + AppVersion,
		Width:            defaultWinW,
		Height:           defaultWinH,
		MinWidth:         980,
		MinHeight:        640,
		Frameless:        true,
		StartHidden:      startHidden,
		CSSDragProperty:  "--wails-draggable",
		CSSDragValue:     "drag",
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 31, G: 31, B: 31, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		Windows:          &wailswin.Options{Theme: wailswin.Light},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "XT-PinmingProjects-Client",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowFromTray()
			},
		},
		// 拖文件到窗口即上传到当前打开的分类
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
	})
	if err != nil {
		winui.ReportError(title, logPath, fmt.Sprintf("界面启动失败: %v", err))
	}
}
