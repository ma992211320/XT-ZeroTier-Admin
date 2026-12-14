package meshdesk

import (
	"context"
	"net/http"
)

// AppVersion 由 -ldflags "-X pinming-remote/internal/meshdesk.AppVersion=..." 注入。
var AppVersion = "dev"

// HostProduct 独立组网助手是 meshhelper。XT盒子在启动时改成 xtbox，
// 这样更新和卸载都走盒子安装包，不再下载单独的组网助手。
var HostProduct = "meshhelper"

func UseBoxHost(transport http.RoundTripper) {
	HostProduct = "xtbox"
	httpClient.Transport = transport
}

func watchTaskName() string {
	if HostProduct == "xtbox" {
		return "XTBoxMeshWatch"
	}
	return "XTMeshHelperWatch"
}

func RunWatch() { runWatch() }

func StartBoxWatch() {
	if HostProduct == "xtbox" {
		kickWatch()
	}
}

// Startup 给窗口进程用。嵌在盒子里时不建托盘，只记下窗口上下文并唤醒后台。
func (a *App) Startup(ctx context.Context) {
	if HostProduct == "xtbox" {
		a.mu.Lock()
		a.ctx = ctx
		a.mu.Unlock()
		kickWatch()
		return
	}
	a.startup(ctx)
}

func (a *App) BeforeClose(ctx context.Context) bool { return a.beforeClose(ctx) }

func (a *App) Shutdown(ctx context.Context) { a.shutdown(ctx) }

func (a *App) ShowWindow() { a.showWindow() }
