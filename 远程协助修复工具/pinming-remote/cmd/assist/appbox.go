package main

// 品茗盒子一键安装的前端绑定。
// 盒子自带的 Tools\RockTool\ReadLock.exe 是授权总数/到期日的唯一来源，
// 新机器上没装盒子时「授权明细」只有占用没有总数，这里给一键补齐的入口。

import (
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/boxsetup"
)

// BoxStatus 本机品茗盒子状态（装没装、读锁工具与明文路径）。
func (a *App) BoxStatus() boxsetup.Status {
	cfg := a.GetConfig()
	return boxsetup.Query(cfg.ReadLockPath)
}

// BoxInstall 一键下载安装品茗盒子。
// 安装包 150 MB 上下，下载进度走 box:progress 事件；安装要管理员，会弹一次 UAC。
// 装完自动定位到 ReadLock.exe 时把路径记进配置，省得下次再找。
func (a *App) BoxInstall() string {
	cfg := a.GetConfig()
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "box:progress", map[string]int64{"done": done, "total": total})
	}
	msg, err := boxsetup.Install(cfg.ApiBase, cfg.ReadLockPath, progress)
	if err != nil {
		return "失败：" + err.Error()
	}
	if st := boxsetup.Query(cfg.ReadLockPath); st.Installed && cfg.ReadLockPath == "" {
		cfg.ReadLockPath = st.ReadLockExe
		a.SaveConfig(cfg)
	}
	return msg
}
