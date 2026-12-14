// XTLockHelper —— XT网络锁助手：租用品茗网络锁的一站式客户端。
// 登录本站账号 → 装 ZeroTier 并加入品茗网络锁网络 → 用余额购买/续费本机节点授权 →
// 品茗盒子与各品茗软件的网络锁指向锁主机 → 一键打开软件。
// 需要管理员的步骤（装 ZeroTier/加网、装盒子、改 Program Files 里的 jencli.ini）
// 走 internal/elevate 弹 UAC，其余都是普通权限。
package main

import (
	"embed"
	"os"
	_ "pinming-remote/internal/legal" // 版权声明编进程序

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"pinming-remote/internal/boxsetup"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/pmnet"
	"pinming-remote/internal/prodlock"
	"pinming-remote/internal/winsys"
	"pinming-remote/internal/ztsetup"
)

//go:embed all:frontend/dist
var assets embed.FS

// AppVersion 由 -ldflags "-X main.AppVersion=..." 注入。
var AppVersion = "dev"

func main() {
	// 带 --elevated 说明这次启动是自己以管理员身份拉起来干活的：执行任务、写结果文件就退出。
	if t := elevate.ParseArgs(os.Args); t != nil {
		if !ztsetup.HandleElevated(t) && !boxsetup.HandleElevated(t) && !pmnet.HandleElevated(t) && !prodlock.HandleElevated(t) && !handleRestoreElevated(t) {
			_ = elevate.WriteResult(t.ResultPath, false, "未知的管理员任务: "+t.Name)
		}
		winsys.SaveZeroTierToken()
		return
	}

	// 登录时由计划任务拉起的后台检查：不开窗口，到期自动恢复配置
	for _, arg := range os.Args[1:] {
		if arg == "--watch" {
			runWatch()
			return
		}
		if arg == "--uninstall-cleanup" {
			runUninstallCleanup()
			return
		}
	}

	app := NewApp()
	err := wails.Run(&options.App{
		Title:            "XT网络锁助手 v" + AppVersion,
		Width:            980,
		Height:           760,
		MinWidth:         820,
		MinHeight:        600,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 243, G: 245, B: 249, A: 255},
		OnStartup:        app.startup,
		Bind:             []interface{}{app},
		Windows:          &windows.Options{Theme: windows.Light},
	})
	if err != nil {
		panic(err)
	}
}
