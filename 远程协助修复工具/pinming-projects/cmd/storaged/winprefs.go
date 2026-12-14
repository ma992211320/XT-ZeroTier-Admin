package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/wintray"
)

func (a *App) initWindow(startHidden bool) {
	a.win = &wintray.Session{
		Kind:        wintray.KindStorage,
		Tip:         "XT项目管理 · 储存端",
		StartHidden: startHidden,
		Hide: func() {
			if a.ctx != nil {
				runtime.WindowHide(a.ctx)
			}
		},
		Show: func() {
			if a.ctx == nil {
				return
			}
			runtime.WindowUnminimise(a.ctx)
			runtime.WindowShow(a.ctx)
		},
		Quit: func() {
			if a.win != nil {
				a.win.Stop()
			}
			if a.ctx != nil {
				runtime.Quit(a.ctx)
			}
		},
	}
}

// WindowPrefs 关闭行为与设置窗口开机自启（不管服务）。
func (a *App) WindowPrefs() wintray.View {
	if a.win == nil {
		return wintray.View{CloseAction: wintray.ActionAsk}
	}
	return a.win.Prefs()
}

// SetCloseAction 记住点关闭时询问、缩到托盘或退出。
func (a *App) SetCloseAction(action string) error {
	if a.win == nil {
		return nil
	}
	return a.win.SetCloseAction(action)
}

// SetAutoStart 开关登录时打开设置窗口，不影响储存端服务。
func (a *App) SetAutoStart(on bool) error {
	if a.win == nil {
		return nil
	}
	return a.win.SetAutoStart(on)
}

// HideToTray 窗口离开任务栏，出现在右下角托盘。
func (a *App) HideToTray() error {
	if a.win == nil {
		return nil
	}
	return a.win.HideToTray()
}

// ShowFromTray 从托盘或第二次启动时打开窗口。
func (a *App) ShowFromTray() {
	if a.win != nil {
		a.win.ShowWindow()
	}
}

// QuitApp 去掉托盘并退出设置界面，服务继续跑。
func (a *App) QuitApp() {
	if a.win != nil {
		a.win.Stop()
	}
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

func (a *App) shutdown(_ context.Context) {
	if a.win != nil {
		a.win.Stop()
	}
}
