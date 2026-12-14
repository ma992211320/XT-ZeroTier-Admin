//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"pinming-remote/internal/winsys"
	"strings"
	"time"
)

type NetworkOverview struct {
	Host         string        `json:"host"`
	Installed    bool          `json:"installed"`
	Service      string        `json:"service"`
	Address      string        `json:"address"`
	Online       bool          `json:"online"`
	Version      string        `json:"version"`
	Networks     []networkItem `json:"networks"`
	LeftNetworks []networkItem `json:"leftNetworks"`
	Error        string        `json:"error"`
}

func (a *App) NetworkStatus() NetworkOverview {
	host, _ := os.Hostname()
	status, _ := winsys.ServiceStatus("ZeroTierOneService")
	r := NetworkOverview{Host: host, Installed: winsys.FindZeroTierCli() != "", Service: status, Networks: []networkItem{}, LeftNetworks: leftNetworks(nil)}
	if !r.Installed {
		r.Error = "尚未安装 ZeroTier，请到通用工具安装"
		return r
	}
	if status != "Running" {
		r.Error = "ZeroTier 服务未运行"
		return r
	}
	var info struct {
		Address string `json:"address"`
		Online  bool   `json:"online"`
		Version string `json:"version"`
	}
	if json.Unmarshal([]byte(winsys.RunZeroTierCli("-j", "info")), &info) != nil {
		r.Error = "无法读取本机状态，请点击授权读取本机状态"
		return r
	}
	r.Address, r.Online, r.Version = info.Address, info.Online, info.Version
	items, err := parseNetworks(winsys.RunZeroTierCli("-j", "listnetworks"))
	if err != nil {
		r.Error = err.Error()
	} else {
		adapters := zeroTierAdapters()
		for i := range items {
			for _, adapter := range adapters {
				if strings.EqualFold(items[i].MAC, adapter.mac) {
					items[i].Paused = adapter.disabled
					items[i].CanPause = true
					break
				}
			}
		}
		r.Networks = items
		r.LeftNetworks = leftNetworks(items)
	}
	return r
}
func (a *App) AuthorizeNetwork() string {
	if err := runAdmin("box-zt-auth", nil, 2*time.Minute); err != nil {
		return err.Error()
	}
	return ""
}
func (a *App) ChangeNetwork(id, action string) string {
	networkActionMu.Lock()
	defer networkActionMu.Unlock()
	id = strings.TrimSpace(id)
	if !validNetworkID(id) || (action != "join" && action != "leave") {
		return "网络 ID 或操作无效"
	}
	if action == "leave" && !a.consumeNetworkRemovalUnlock() {
		return "移除操作已锁定，请先解锁移除，再确认退出"
	}
	item := networkItem{ID: strings.ToLower(id)}
	if action == "leave" {
		snapshot := a.NetworkStatus()
		for _, n := range snapshot.Networks {
			if strings.EqualFold(n.ID, id) {
				item = n
				break
			}
		}
	}
	if err := runAdmin("box-zt-network", []string{strings.ToLower(id), action}, 2*time.Minute); err != nil {
		return err.Error()
	}
	if err := updateNetworkHistory(item, action == "leave"); err != nil {
		return "网络操作已完成，但保存本机重新加入记录失败，请记住网络 ID：" + id
	}
	return ""
}
func changeNetworkAdmin(args []string) error {
	if len(args) != 2 || !validNetworkID(args[0]) || (args[1] != "join" && args[1] != "leave") {
		return errors.New("网络操作参数无效")
	}
	if winsys.FindZeroTierCli() == "" {
		return errors.New("请先安装 ZeroTier")
	}
	out := winsys.RunZeroTierCli(args[1], args[0])
	if !strings.HasPrefix(strings.TrimSpace(out), "200") {
		return errors.New("网络操作失败，请检查 ZeroTier 服务与授权")
	}
	winsys.SaveZeroTierToken()
	return nil
}

// StartNetworkService only starts the existing service; it never changes networks or firewall rules.
func (a *App) StartNetworkService() string {
	if winsys.FindZeroTierCli() == "" {
		return "请先到应用中心安装 ZeroTier"
	}
	if err := runAdmin("box-zt-start", nil, 2*time.Minute); err != nil {
		return err.Error()
	}
	return ""
}
func startNetworkServiceAdmin() error {
	state, found := winsys.ServiceStatus("ZeroTierOneService")
	if !found {
		return errors.New("ZeroTier 服务不存在，请先安装")
	}
	if state == "Running" {
		return nil
	}
	_, err := winsys.RunHidden(30*time.Second, filepath.Join(os.Getenv("SystemRoot"), "System32", "sc.exe"), "start", "ZeroTierOneService")
	if err != nil {
		return errors.New("启动 ZeroTier 服务失败，请检查安装或使用远程协助工具")
	}
	for i := 0; i < 15; i++ {
		state, _ = winsys.ServiceStatus("ZeroTierOneService")
		if state == "Running" {
			return nil
		}
		time.Sleep(time.Second)
	}
	return errors.New("服务正在启动，请稍后重新读取状态")
}
