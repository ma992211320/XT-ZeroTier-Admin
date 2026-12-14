package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"pinming-projects/internal/pmclient"
)

// 多台储存端按名字切换。用户看不到也不用管 IP：同一台储存端从虚拟网、局域网连都是它，
// 授权跟着设备走，批准一次哪条线路都能用。

// ServerEntry 界面上的一台储存端。Host/Port 只给切换用，界面不显示。
type ServerEntry struct {
	InstallID string `json:"installId"`
	Name      string `json:"name"`
	Current   bool   `json:"current"`
	Online    bool   `json:"online"`
	Known     bool   `json:"known"` // 连过
	Version   string `json:"version,omitempty"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
}

func entryKey(installID, host string, port int) string {
	if installID != "" {
		return installID
	}
	return host + ":" + strconv.Itoa(port)
}

// ServerList 连过的储存端加上现在网里找得到的，按安装 ID 合并，当前那台排第一。
func (a *App) ServerList() []ServerEntry {
	cur := a.cli.ServerKey()
	byKey := map[string]*ServerEntry{}
	var order []string
	add := func(e ServerEntry) *ServerEntry {
		k := entryKey(e.InstallID, e.Host, e.Port)
		if old := byKey[k]; old != nil {
			return old
		}
		cp := e
		byKey[k] = &cp
		order = append(order, k)
		return &cp
	}
	cfg := a.cli.Config()
	if a.cli.Configured() {
		e := add(ServerEntry{InstallID: cfg.InstallID, Host: cfg.Host, Port: cfg.Port, Current: true, Known: true})
		e.Online = a.isConnOK()
	}
	for _, ks := range a.cli.KnownServers() {
		e := add(ServerEntry{InstallID: ks.InstallID, Name: ks.Name, Host: ks.Host, Port: ks.Port, Known: true})
		if e.Name == "" {
			e.Name = ks.Name
		}
	}
	if found, err := pmclient.Discover(1500 * time.Millisecond); err == nil {
		for _, r := range found {
			if r.InstallID == "" {
				// 旧储存端应答里没有安装 ID：按地址对上连过的那条，别列两遍
				for _, k := range order {
					if e := byKey[k]; e.Host == r.Host && e.Port == r.APIPort {
						r.InstallID = e.InstallID
						break
					}
				}
			}
			e := add(ServerEntry{InstallID: r.InstallID, Name: r.ServerName, Host: r.Host, Port: r.APIPort})
			e.Online = true
			e.Version = r.Version
			if r.ServerName != "" {
				e.Name = r.ServerName
			}
			if !e.Current {
				e.Host, e.Port = r.Host, r.APIPort // 发现到的地址最新
			}
		}
	}
	out := make([]ServerEntry, 0, len(order))
	for _, k := range order {
		e := byKey[k]
		e.Current = k == cur || (e.Current && cur == entryKey("", e.Host, e.Port))
		if e.Name == "" {
			e.Name = "储存端 " + e.Host
		}
		out = append(out, *e)
	}
	return out
}

// SwitchServer 按名字（安装 ID）切到另一台储存端；没安装 ID 的老储存端按地址。
func (a *App) SwitchServer(installID, host string, port int) (ConnState, error) {
	before := a.cli.ServerKey()
	switched := false
	if installID != "" {
		for _, ks := range a.cli.KnownServers() {
			if ks.InstallID == installID {
				if err := a.cli.UseServer(ks, host, port); err != nil {
					return ConnState{}, err
				}
				switched = true
				break
			}
		}
	}
	if !switched {
		if host == "" {
			return ConnState{}, fmt.Errorf("找不到这台储存端，请点「自动查找」")
		}
		if err := a.cli.SetServer(host, port); err != nil {
			return ConnState{}, err
		}
	}
	mid := a.cli.ServerKey()
	if mid != before {
		a.afterServerSwitch()
	}
	st := a.GetState()
	if a.cli.ServerKey() != mid {
		a.afterServerSwitch() // 没连过的储存端，安装 ID 是 hello 之后才知道的
	}
	return st, nil
}

// healAddress 当前储存端连不上时，按安装 ID 在网里重新找它：虚拟网 IP 变了也能自己接上。
// 一分钟最多找一次，在后台跑，不挡界面。
func (a *App) healAddress() {
	cfg := a.cli.Config()
	if cfg.InstallID == "" {
		return
	}
	a.mu.Lock()
	if time.Since(a.healAt) < time.Minute {
		a.mu.Unlock()
		return
	}
	a.healAt = time.Now()
	a.mu.Unlock()
	go func() {
		found, err := pmclient.Discover(2 * time.Second)
		if err != nil {
			return
		}
		for _, r := range found {
			if r.InstallID != cfg.InstallID || (r.Host == cfg.Host && r.APIPort == cfg.Port) {
				continue
			}
			for _, ks := range a.cli.KnownServers() {
				if ks.InstallID == r.InstallID {
					_ = a.cli.UseServer(ks, r.Host, r.APIPort)
					a.emit("toast", map[string]any{"msg": "「" + r.ServerName + "」换了地址，已自动接上"})
					return
				}
			}
		}
	}()
}

// ForgetServer 从列表里删掉一台连过的储存端（当前这台删不掉）。
func (a *App) ForgetServer(installID string) { a.cli.ForgetServer(installID) }

// afterServerSwitch 换了储存端后收拾现场：
// 别家的传输暂停（切回来自动继续），网络位置换成这台的共享，网盘同步只对绑定的那台生效。
func (a *App) afterServerSwitch() {
	a.q.ServerChanged()
	go func() {
		_, _ = a.SyncPlaces()
	}()
	go a.cli.RefreshRoute(context.Background(), nil, true)
}

// isConnOK 上次探测是否已连上。
func (a *App) isConnOK() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.connOK
}

// driveBoundHere 网盘同步是否绑定在当前储存端。
func (a *App) driveBoundHere() bool {
	cfg := a.cli.Config()
	return cfg.DriveServer == "" || cfg.DriveServer == a.cli.ServerKey()
}

// adoptDriveServer 老配置开着同步但没记绑定哪台：绑到当前这台。
func (a *App) adoptDriveServer() {
	cfg := a.cli.Config()
	if cfg.DriveSync && cfg.DriveServer == "" && cfg.InstallID != "" {
		cfg.DriveServer = cfg.InstallID
		_ = pmclient.SaveConfig(cfg)
	}
}
