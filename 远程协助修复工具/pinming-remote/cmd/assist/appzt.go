package main

// ZeroTier 一键安装/加网/网卡类别修复，以及把本机节点登记到面板的前端绑定。
// 授权仍在面板完成：工具只上报「节点 ID + 使用人姓名」，管理员点一下放行。

import (
	"errors"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"pinming-remote/internal/enroll"
	"pinming-remote/internal/ztsetup"
)

// ZtStatus ZeroTier 页的四步状态（装了没 → 服务 → 加没加网 → 授权）。
func (a *App) ZtStatus() ztsetup.Status {
	cfg := a.GetConfig()
	return ztsetup.Query(cfg.NetworkID)
}

// ZtInstallAndJoin 一键安装 ZeroTier 并加入品茗网络锁的网络。
// 未安装时先下载安装包（进度走 zt:progress 事件），再用一次 UAC 完成安装 + 加网。
func (a *App) ZtInstallAndJoin() string {
	cfg := a.GetConfig()
	progress := func(done, total int64) {
		runtime.EventsEmit(a.ctx, "zt:progress", map[string]int64{"done": done, "total": total})
	}
	msg, err := ztsetup.InstallAndJoin(cfg.ApiBase, cfg.NetworkID, progress)
	if err != nil {
		return "失败：" + err.Error()
	}
	return msg
}

// ZtFixCategory 把 ZeroTier 网卡的网络类别从公用改成专用。
func (a *App) ZtFixCategory() string {
	msg, err := ztsetup.FixCategory()
	if err != nil {
		return "失败：" + err.Error()
	}
	return msg
}

// EnrollMember 把本机节点和使用人姓名登记到面板，等管理员授权。
// 刚 join 完控制器还看不到节点是常态，这里自动重试几次。
func (a *App) EnrollMember(name string) string {
	cfg := a.GetConfig()
	st := ztsetup.Query(cfg.NetworkID)
	if st.NodeID == "" {
		return "失败：拿不到本机 ZeroTier 节点 ID，请先安装并启动 ZeroTier"
	}

	var lastErr error
	for i := 0; i < 5; i++ {
		r, err := enroll.Submit(cfg.ApiBase, cfg.ApiToken, cfg.NetworkID, st.NodeID, name, 8*time.Second)
		if err == nil {
			if r.Authorized {
				return "已登记为「" + r.Name + "」，该节点已获授权。"
			}
			if !r.NameSaved {
				return "该节点在面板已登记为「" + r.Name + "」，等待管理员授权。"
			}
			return "已登记为「" + r.Name + "」，等待管理员在面板授权后即可分配 IP。"
		}
		lastErr = err
		if !errors.Is(err, enroll.ErrNotJoined) {
			break
		}
		time.Sleep(3 * time.Second)
	}
	return "失败：" + lastErr.Error()
}

// ---------------------------------------------------------------------------
// 无边框窗口的标题栏按钮
// ---------------------------------------------------------------------------

// WindowMinimise 最小化。
func (a *App) WindowMinimise() { runtime.WindowMinimise(a.ctx) }

// WindowToggleMaximise 最大化/还原。
func (a *App) WindowToggleMaximise() { runtime.WindowToggleMaximise(a.ctx) }

// WindowClose 关闭程序。
func (a *App) WindowClose() { runtime.Quit(a.ctx) }
