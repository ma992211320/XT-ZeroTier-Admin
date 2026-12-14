// XTRemotePrint —— XT远程打印。
//
// 一个 exe 两种身份：
//   - 被服务管理器拉起（或 -service）时以 Windows 服务身份常驻（SYSTEM，开机自启），
//     负责共享端收打印数据、使用端转发打印数据；
//   - 双击运行时打开设置界面（需要管理员：要装驱动、加打印机），
//     界面只改设置文件，服务每 2 秒读一次。
package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	_ "pinming-projects/internal/legal" // 版权声明编进程序
	"syscall"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailswin "github.com/wailsapp/wails/v2/pkg/options/windows"

	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
	"pinming-projects/internal/winui"
)

//go:embed all:frontend/dist
var assets embed.FS

const appTitle = rprint.ProductTitle

var (
	asService = flag.Bool("service", false, "以 Windows 服务身份运行（服务管理器调用）")
	install   = flag.Bool("install", false, "安装为开机自启服务")
	uninstall = flag.Bool("uninstall", false, "卸载服务，删除本程序添加的远程打印机")
	console   = flag.Bool("console", false, "在控制台前台运行（排障用）")
	waitPID   = flag.Int("wait-pid", 0, "更新后等待旧界面进程退出再开窗口")
)

func main() {
	if isWindowsService() {
		if err := runService(); err != nil {
			log.Println("服务运行失败:", err)
		}
		return
	}
	flag.Parse()
	if *install || *uninstall || *console || *asService {
		attachParentConsole()
	}
	switch {
	case *install:
		if err := installService(); err != nil {
			exit("安装服务失败: %v", err)
		}
		fmt.Println("服务已安装并启动:", serviceState())
	case *uninstall:
		removeAllRemotes()
		if err := uninstallService(); err != nil {
			exit("卸载服务失败: %v", err)
		}
		fmt.Println("服务已卸载")
	case *asService:
		if err := runService(); err != nil {
			log.Println("服务运行失败:", err)
		}
	case *console:
		runConsole()
	default:
		runUI()
	}
}

func runConsole() {
	rt := newRuntime()
	rt.Start()
	fmt.Println("按 Ctrl+C 停止。")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	rt.Stop()
}

// removeAllRemotes 卸载时把本程序加的打印机和端口删掉，不留下点了没反应的打印机。
func removeAllRemotes() {
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return
	}
	for _, r := range cfg.Remotes {
		_ = rprint.RemoveLocalPrinter(r.LocalName, r.LocalPort)
	}
	_ = winsys.RemoveFirewallRule(fwRule)
}

func uiLogPath() string { return filepath.Join(rprint.DataDir(), "ui.log") }

func runUI() {
	logPath := uiLogPath()
	update.SetLogger(func(msg string) { winui.AppendLog(logPath, msg) })
	if *waitPID > 0 {
		update.WaitForPredecessor(*waitPID, update.MutexPrinter)
	}
	winui.AppendLog(logPath, "界面启动 v"+AppVersion)
	update.CleanupOldExe()
	if !winsys.IsAdmin() {
		// 清单里已要求管理员，这里兜底（比如被别的程序以普通权限拉起）
		if err := winui.RelaunchElevated(); err != nil {
			winui.ReportError(appTitle, logPath, "XT远程打印需要管理员权限（要安装驱动、添加打印机）。\n请右键 →「以管理员身份运行」。")
		}
		return
	}
	if !winui.EnsureWebView2(appTitle, logPath) {
		return
	}
	app := NewApp()
	err := wails.Run(&options.App{
		Title:            appTitle + " v" + AppVersion,
		Width:            1040,
		Height:           720,
		MinWidth:         900,
		MinHeight:        600,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 245, G: 247, B: 250, A: 255},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		Bind:             []any{app},
		Windows:          &wailswin.Options{Theme: wailswin.Light},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: uiInstanceID(),
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.show()
			},
		},
	})
	if err != nil {
		winui.ReportError(appTitle, logPath, fmt.Sprintf("界面启动失败: %v", err))
	}
}

func exit(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
	os.Exit(1)
}

func uiInstanceID() string {
	if rprint.PaidEdition {
		return "XT-" + rprint.DataDirName + "-UI"
	}
	return "XT-RemotePrint-UI"
}
