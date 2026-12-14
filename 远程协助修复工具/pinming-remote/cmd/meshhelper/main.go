// XTMeshHelper —— XT组网助手：让本机上网流量经同一 ZeroTier 网络里的出口设备出去，像 VPN 一样，
// 组网互访照常。出口由网站管理员在网络详情里设置，本机走哪个出口可以在网站或本程序里选。
//
// 两个进程分工：
//   - 窗口（普通权限）：登录、查看和选择出口、装 ZeroTier 并加网。
//   - 后台（--watch，安装时登记为「登录时以最高权限运行」的计划任务）：每 10 秒拉一次配置（保存后立即唤醒），
//     改路由、检测出口是否连得上、连不上自动恢复直连。改路由需要管理员，所以只在后台做。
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
	"pinming-remote/internal/meshguard"
	"pinming-remote/internal/ztsetup"
)

//go:embed all:frontend/dist
var assets embed.FS

// AppVersion 由 -ldflags "-X main.AppVersion=..." 注入。
var AppVersion = "dev"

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
			runWatch()
			return
		case "--clear":
			// 卸载时由安装包以管理员身份调用：撤掉本程序加过的路由
			st := loadRuleSettings()
			st.Applications = nil
			st.DNSProtection = false
			st.FollowExitTimeZone = false
			if st.Mode == "apps" {
				st.Mode = "global"
			}
			if err := saveRuleSettings(st); err != nil {
				watchLog("保存解除保护设置失败：" + err.Error())
				os.Exit(1)
			}
			if err := syncDNSProtection(false); err != nil {
				watchLog("恢复 DNS 设置失败：" + err.Error())
				os.Exit(1)
			}
			if err := restoreClashForRecovery(); err != nil {
				watchLog("恢复 Clash 交接失败：" + err.Error())
				os.Exit(1)
			}
			if err := syncManagedTimeZone(nil); err != nil {
				watchLog("恢复时区失败：" + err.Error())
				os.Exit(1)
			}
			if err := meshguard.Apply(nil); err != nil {
				watchLog("解除应用保护失败：" + err.Error())
				os.Exit(1)
			}
			clearRoutes("卸载")
			return
		}
	}

	app := NewApp()
	err := wails.Run(&options.App{
		Title:            "XT组网助手 v" + AppVersion,
		Width:            900,
		Height:           700,
		MinWidth:         760,
		MinHeight:        560,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 243, G: 245, B: 249, A: 255},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		// Keep the identity stable across versions and launchers. --watch and
		// elevated maintenance commands return above and do not take this lock.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "XT.MeshHelper.Desktop",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				app.showWindow()
			},
		},
		Bind:    []interface{}{app},
		Windows: &windows.Options{Theme: windows.Light},
	})
	if err != nil {
		panic(err)
	}
}
