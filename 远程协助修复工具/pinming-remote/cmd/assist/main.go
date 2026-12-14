// PinmingRemoteAssist —— XT远程修复助手（Go + Wails 版）。
// 在协助端电脑运行：ZeroTier 检查 → 连通锁主机 → 运行状态 → 远程读锁。
// 除了用户主动点的 ZeroTier 一键安装/加网/改网卡类别、品茗盒子一键安装、
// 本机盒子/各软件 jencli.ini 备份后修复，其余全是只读查询。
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
	"pinming-remote/internal/ztsetup"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 带 --elevated 说明这次启动是自己以管理员身份拉起来干活的：
	// 执行任务、把结果写进结果文件就退出，不开窗口。
	if t := elevate.ParseArgs(os.Args); t != nil {
		if !handleAssistRepair(t) && !handleRemoteElevated(t) && !ztsetup.HandleElevated(t) && !boxsetup.HandleElevated(t) && !pmnet.HandleElevated(t) && !prodlock.HandleElevated(t) {
			_ = elevate.WriteResult(t.ResultPath, false, "未知的管理员任务: "+t.Name)
		}
		return
	}

	app := NewApp()
	err := wails.Run(&options.App{
		Title:     "XT远程修复助手 v" + AppVersion,
		Width:     1100,
		Height:    760,
		MinWidth:  920,
		MinHeight: 620,
		// 无边框：标题栏由前端自绘（Win11 风格，右上角留登录入口）
		Frameless: true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 243, G: 245, B: 249, A: 255},
		OnStartup:        app.startup,
		Bind:             []interface{}{app},
		Windows: &windows.Options{
			Theme: windows.Light,
		},
	})
	if err != nil {
		panic(err)
	}
}
