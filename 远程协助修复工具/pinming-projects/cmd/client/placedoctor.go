package main

import (
	"context"
	"fmt"
	"time"

	"pinming-projects/internal/winplace"
	"pinming-projects/internal/winsys"
)

// PlaceCheck 网络位置自检的一项。
type PlaceCheck struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Hint   string `json:"hint"`
	CanFix bool   `json:"canFix"`
}

// PlaceDoctorReport 自检结果。
type PlaceDoctorReport struct {
	Checks []PlaceCheck `json:"checks"`
	OK     bool         `json:"ok"`
}

// PlaceDoctor 检查 WebClient、本机入口、储存端列表、系统代理。
func (a *App) PlaceDoctor() PlaceDoctorReport {
	checks := []PlaceCheck{
		a.checkWebClient(),
		a.checkPlacePort(),
		a.checkStorageList(),
		a.checkProxy(),
	}
	ok := true
	for _, c := range checks {
		if !c.OK {
			ok = false
		}
	}
	return PlaceDoctorReport{Checks: checks, OK: ok}
}

// FixWebClient 提权把 WebClient 设为自动启动并拉起。会弹一次 UAC。
func (a *App) FixWebClient() (string, error) {
	msg, err := winplace.FixWebClient()
	if err != nil {
		return "", err
	}
	return msg, nil
}

func (a *App) checkWebClient() PlaceCheck {
	c := PlaceCheck{ID: "webclient", Name: "WebClient 服务"}
	st, found := winsys.ServiceStatus("WebClient")
	if !found {
		c.Detail = "本机没有 WebClient 服务"
		c.Hint = "家庭版或精简版 Windows 可能缺少此服务，网络位置打不开时请用用户端浏览"
		return c
	}
	if st == "Running" {
		c.OK = true
		c.Detail = "正在运行"
		return c
	}
	c.Detail = "当前状态：" + st
	c.Hint = "点「修复 WebClient」会弹一次管理员确认，把服务设为自动启动"
	c.CanFix = true
	return c
}

func (a *App) checkPlacePort() PlaceCheck {
	c := PlaceCheck{ID: "dav", Name: "本机文件夹入口"}
	a.placeMu.Lock()
	port := 0
	if a.placeSrv != nil {
		port = a.placeSrv.Port()
	}
	a.placeMu.Unlock()
	if port == 0 {
		c.OK = true
		c.Detail = "尚未开放（还没勾选要显示的共享）"
		return c
	}
	if err := probePlacePort(port, a.networkPlaceScope()); err != nil {
		c.Detail = err.Error()
		c.Hint = "关掉再打开用户端，或取消后重新勾选「此电脑」"
		return c
	}
	c.OK = true
	c.Detail = fmt.Sprintf("127.0.0.1:%d 可访问", port)
	return c
}

func (a *App) checkStorageList() PlaceCheck {
	c := PlaceCheck{ID: "storage", Name: "储存端列表"}
	if !a.cli.Configured() {
		c.Detail = "还没连接储存端"
		c.Hint = "先在连接设置里找到储存端"
		return c
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), placeListTimeout)
	defer cancel()
	_, err := a.cli.SharesCtx(ctx)
	elapsed := time.Since(start)
	if err != nil {
		c.Detail = err.Error()
		c.Hint = fmt.Sprintf("超过 %d 秒无响应时，资源管理器会报错而不是卡住", int(placeListTimeout.Seconds()))
		return c
	}
	c.OK = true
	c.Detail = fmt.Sprintf("列表接口 %d 毫秒", elapsed.Milliseconds())
	return c
}

func (a *App) checkProxy() PlaceCheck {
	c := PlaceCheck{ID: "proxy", Name: "系统代理"}
	auto, pac := winsys.IEProxyAuto()
	if !auto && pac == "" {
		c.OK = true
		c.Detail = "未开启自动检测代理"
		return c
	}
	if pac != "" {
		c.Detail = "已配置自动配置脚本"
		if len(pac) < 80 {
			c.Detail += "：" + pac
		}
	} else {
		c.Detail = "已开启「自动检测设置」"
	}
	c.Hint = "到「Internet 选项 → 连接 → 局域网设置」取消自动检测和自动配置脚本，WebDAV 才不会卡很久"
	return c
}
