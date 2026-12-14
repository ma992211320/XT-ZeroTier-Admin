//go:build windows

// XTBox —— XT盒子：本站所有 Windows 软件的安装、更新、打开、卸载一处搞定。
// 软件清单由网站后台「XT盒子」配置（/api/box/catalog），要登录或购买的软件服务器按账号决定给不给下载。
// 登录后别的 XT 软件（网络锁助手、项目管理）启动时借盒子的账号自动登录（internal/boxsso）。
// Windows 组网出口、分流和防护在盒子里完成，后台由本程序 --watch 以最高权限运行。
// 盒子平时普通权限运行，安装/卸载时弹一次 UAC，由管理员身份的自身执行（--elevated）。
// 同一用户只开一个盒子：再次打开时把已开的窗口调到前面，新进程直接退出。
package main

import (
	"context"
	"embed"
	"os"
	_ "pinming-remote/internal/legal" // 版权声明编进程序

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"pinming-remote/internal/elevate"
	"pinming-remote/internal/meshdesk"
	"pinming-remote/internal/winsys"
)

//go:embed all:frontend/dist
var assets embed.FS

// AppVersion 由 -ldflags "-X main.AppVersion=..." 注入。
var AppVersion = "dev"

func main() {
	if t := elevate.ParseArgs(os.Args); t != nil {
		handleElevated(t)
		return
	}
	httpClient.Transport = newWebsiteTransport(meshdesk.ControlSiteTransport())
	meshdesk.UseBoxHost(httpClient.Transport)
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--watch":
			meshdesk.RunWatch()
			return
		case "--clear":
			if winsys.StandaloneMeshInstalled() {
				return
			}
			os.Exit(meshdesk.RunClear())
		}
	}
	app := NewApp()
	mesh := meshdesk.NewApp()
	err := wails.Run(&options.App{
		Title:     "XT盒子 " + displayBoxVersion(),
		Frameless: true,
		Width:     1180,
		Height:    830,
		MinWidth:  760,
		MinHeight: 540,
		AssetServer: &assetserver.Options{
			Assets: assets,
			Handler: projectsManualHandler(func() bool {
				return app.NetworkStatus().ProjectsManual
			}),
		},
		BackgroundColour: &options.RGBA{R: 32, G: 35, B: 40, A: 255},
		OnStartup: func(ctx context.Context) {
			app.startup(ctx)
			mesh.Startup(ctx)
		},
		Bind:    []interface{}{app, mesh},
		Windows: &windows.Options{Theme: windows.Dark},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "xtbox-7e0400c5-bcab-42cc-8c99-936cefbe2b67",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.bringToFront() },
		},
	})
	if err != nil {
		panic(err)
	}
}

func (a *App) StandaloneMeshInstalled() bool {
	return winsys.StandaloneMeshInstalled()
}

func (a *App) StartEmbeddedMesh() string {
	if winsys.StandaloneMeshInstalled() {
		return "请先卸载独立版，再使用 XT盒子内置组网。"
	}
	meshdesk.StartBoxWatch()
	return ""
}
