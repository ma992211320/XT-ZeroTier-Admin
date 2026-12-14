// XTMeshHelper —— XT组网助手：让本机上网流量经同一 ZeroTier 网络里的出口设备出去，像 VPN 一样，
// 组网互访照常。出口由网站管理员在网络详情里设置，本机走哪个出口可以在网站或本程序里选。
//
// 两个进程分工：
//   - 窗口（普通权限）：登录、查看和选择出口、装 ZeroTier 并加网。
//   - 后台（--watch，安装时登记为「登录时以最高权限运行」的计划任务）：每 10 秒拉一次配置（保存后立即唤醒），
//     改路由、检测出口是否连得上、连不上自动恢复直连。改路由需要管理员，所以只在后台做。
//
// Windows 上的同一套能力也嵌在 XT盒子里。这个独立程序继续给已经装过的电脑更新使用。
package main

import (
	"embed"
	"os"

	_ "pinming-remote/internal/legal" // 版权声明编进程序

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/meshdesk"
	"pinming-remote/internal/ztsetup"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 带 --elevated 说明这次启动是自己以管理员身份拉起来干活的：执行任务、写结果文件就退出。
	if t := elevate.ParseArgs(os.Args); t != nil {
		if !ztsetup.HandleElevated(t) {
			_ = elevate.WriteResult(t.ResultPath, false, "未知的管理员任务: "+t.Name)
		}
		return
	}
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--watch":
			meshdesk.RunWatch()
			return
		case "--clear":
			os.Exit(meshdesk.RunClear())
		}
	}

	app := meshdesk.NewApp()
	err := wails.Run(&options.App{
		Title:            "XT组网助手 v" + meshdesk.AppVersion,
		Width:            900,
		Height:           700,
		MinWidth:         760,
		MinHeight:        560,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 243, G: 245, B: 249, A: 255},
		OnStartup:        app.Startup,
		OnBeforeClose:    app.BeforeClose,
		OnShutdown:       app.Shutdown,
		// Keep the identity stable across versions and launchers. --watch and
		// elevated maintenance commands return above and do not take this lock.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "XT.MeshHelper.Desktop",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				app.ShowWindow()
			},
		},
		Bind:    []interface{}{app},
		Windows: &windows.Options{Theme: windows.Light},
	})
	if err != nil {
		panic(err)
	}
}
