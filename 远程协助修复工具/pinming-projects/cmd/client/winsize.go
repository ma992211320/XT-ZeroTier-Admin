package main

import wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

// 默认窗口大小；屏幕放不下时取屏幕的 92%，再居中。
const (
	defaultWinW = 1360
	defaultWinH = 900
)

func (a *App) fitWindow() {
	screens, err := wruntime.ScreenGetAll(a.ctx)
	if err != nil || len(screens) == 0 {
		return
	}
	sc := screens[0]
	for _, s := range screens {
		if s.IsCurrent || s.IsPrimary && !sc.IsCurrent {
			sc = s
		}
	}
	w, h := fitSize(sc.Size.Width, sc.Size.Height)
	wruntime.WindowSetSize(a.ctx, w, h)
	wruntime.WindowCenter(a.ctx)
}

func fitSize(screenW, screenH int) (int, int) {
	w, h := defaultWinW, defaultWinH
	if screenW > 0 && w > screenW*92/100 {
		w = screenW * 92 / 100
	}
	if screenH > 0 && h > screenH*92/100 {
		h = screenH * 92 / 100
	}
	return w, h
}
