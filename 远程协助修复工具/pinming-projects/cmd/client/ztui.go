package main

import (
	"fmt"
	"strings"
	"sync"

	"pinming-projects/internal/winsys"
	"pinming-projects/internal/ztsetup"
)

// ZTConnView 连接框里的 ZeroTier 状态。
type ZTConnView struct {
	Phase      string   `json:"phase"`
	Installed  bool     `json:"installed"`
	Joined     bool     `json:"joined"`
	Authorized bool     `json:"authorized"`
	NetworkID  string   `json:"networkId"`
	IPs        []string `json:"ips"`
	Hint       string   `json:"hint"`
	Address    string   `json:"address"` // 本机 10 位节点地址，发给管理员授权用
}

// 节点地址装好后就不变，读到一次就记住，省得每次轮询都跑 zerotier-cli info。
var (
	ztAddrMu sync.Mutex
	ztAddr   string
)

func localZTAddress() string {
	ztAddrMu.Lock()
	defer ztAddrMu.Unlock()
	if ztAddr == "" {
		ztAddr = winsys.ZeroTierAddress()
	}
	return ztAddr
}

func (a *App) resolveNwid(nwid string) string {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if nwid == "" && a.cli != nil && a.cli.Config() != nil {
		nwid = strings.ToLower(strings.TrimSpace(a.cli.Config().ZeroTierNetworkID))
	}
	return nwid
}

func (a *App) rememberNwid(nwid string) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if nwid == "" || !ztsetup.IsNWID(nwid) || a.cli == nil {
		return
	}
	_ = a.cli.SaveZeroTierNetworkID(nwid)
}

// ZTConnStatus 连接框刷新本机 ZeroTier。nwid 空则用上次填写的。
func (a *App) ZTConnStatus(nwid string) ZTConnView {
	nwid = a.resolveNwid(nwid)
	st := ztsetup.Query(nwid)
	addr := ""
	if st.Installed {
		addr = localZTAddress()
	}
	return ZTConnView{
		Phase:      st.Phase,
		Installed:  st.Installed,
		Joined:     st.Joined,
		Authorized: st.Authorized,
		NetworkID:  st.NetworkID,
		IPs:        st.IPs,
		Hint:       st.Hint,
		Address:    addr,
	}
}

func (a *App) requireZTReady() error {
	st := a.ZTConnStatus("")
	if st.Phase == ztsetup.PhaseReady {
		return nil
	}
	if st.Hint != "" {
		return fmt.Errorf("%s", st.Hint)
	}
	return fmt.Errorf("请先安装并加入 ZeroTier，等待授权后再连接")
}

// ZTInstall 未安装时下载 MSI 并提权安装；填了有效网络 ID 则同时加入。
func (a *App) ZTInstall(nwid string) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if nwid != "" && !ztsetup.IsNWID(nwid) {
		return "", fmt.Errorf("网络 ID 无效（应为 16 位十六进制）")
	}
	msg, err := ztsetup.InstallAndJoin(a.panelBase(), nwid)
	if err != nil {
		return "", err
	}
	a.rememberNwid(nwid)
	return msg, nil
}

// ZTJoin 已装时提权加入网络。
func (a *App) ZTJoin(nwid string) (string, error) {
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	if !ztsetup.IsNWID(nwid) {
		return "", fmt.Errorf("网络 ID 无效（应为 16 位十六进制）")
	}
	msg, err := ztsetup.JoinNetwork(nwid)
	if err != nil {
		return "", err
	}
	a.rememberNwid(nwid)
	return msg, nil
}
