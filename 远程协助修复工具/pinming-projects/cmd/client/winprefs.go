package main

import (
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-projects/internal/wintray"
)

func (a *App) initWindow(startHidden bool) {
	a.win = &wintray.Session{
		Kind:        wintray.KindClient,
		Tip:         "XT项目管理 · 用户端",
		StartHidden: startHidden,
		Hide: func() {
			if a.ctx != nil {
				wruntime.WindowHide(a.ctx)
			}
		},
		Show: func() {
			if a.ctx == nil {
				return
			}
			wruntime.WindowUnminimise(a.ctx)
			wruntime.WindowShow(a.ctx)
		},
		Quit: func() {
			if a.win != nil {
				a.win.Stop()
			}
			if a.ctx != nil {
				wruntime.Quit(a.ctx)
			}
		},
	}
}

// WindowPrefs 关闭行为与界面开机自启。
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

// SetAutoStart 开关登录时启动用户端。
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

// QuitApp 去掉托盘并退出界面。
func (a *App) QuitApp() {
	if a.win != nil {
		a.win.Stop()
	}
	if a.ctx != nil {
		wruntime.Quit(a.ctx)
	}
}
