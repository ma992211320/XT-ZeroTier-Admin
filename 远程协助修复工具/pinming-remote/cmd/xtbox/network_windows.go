//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"pinming-remote/internal/relayjournal"
	"pinming-remote/internal/winsys"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type NetworkOverview struct {
	Host           string                `json:"host"`
	Installed      bool                  `json:"installed"`
	Service        string                `json:"service"`
	Address        string                `json:"address"`
	Online         bool                  `json:"online"`
	Version        string                `json:"version"`
	Networks       []networkItem         `json:"networks"`
	LeftNetworks   []networkItem         `json:"leftNetworks"`
	Moons          map[string]string     `json:"moons,omitempty"`
	Error          string                `json:"error"`
	Diagnosis      networkDiagnosis      `json:"diagnosis"`
	ProjectsManual bool                  `json:"projectsManual"`
	RelayInstall   string                `json:"relayInstall,omitempty"`
	RelayService   string                `json:"relayService,omitempty"`
	Relay          *relayjournal.Summary `json:"relay,omitempty"`
}

type networkDiagnosis struct {
	ServiceError string `json:"serviceError,omitempty"`
	NodeCheck    string `json:"nodeCheck,omitempty"`
	NetworkCheck string `json:"networkCheck,omitempty"`
}

func (a *App) NetworkStatus() NetworkOverview {
	host, _ := os.Hostname()
	status, serviceErr := winsys.QueryServiceStatus("ZeroTierOneService")
	r := NetworkOverview{Host: host, Installed: winsys.FindZeroTierCli() != "", Service: status, Networks: []networkItem{}, LeftNetworks: leftNetworks(nil)}
	r.RelayInstall = relayInstallWarning()
	if state, found := winsys.ServiceStatus(relayjournal.ServiceName); found && r.RelayInstall == "" {
		r.RelayService = state
		if state == "Running" {
			summary := readRelaySummary()
			now := time.Now().Unix()
			if summary != nil && now-summary.Updated <= 45 && summary.Updated <= now {
				r.Relay = summary
			}
		}
	}
	if errors.Is(serviceErr, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		r.Diagnosis.ServiceError = "missing"
	} else if serviceErr != nil {
		r.Diagnosis.ServiceError = "unreadable"
	}
	if !r.Installed {
		r.Error = "尚未安装 ZeroTier，请到通用工具安装"
		return r
	}
	if serviceErr != nil {
		r.Error = "无法读取 ZeroTier 服务状态"
		if r.Diagnosis.ServiceError == "missing" {
			r.Error = "未找到 ZeroTier 服务，请在通用工具检查安装"
		}
		return r
	}
	if status != "Running" {
		r.Error = "ZeroTier 服务未运行"
		return r
	}
	var info struct {
		Address string `json:"address"`
		Online  *bool  `json:"online"`
		Version string `json:"version"`
	}
	rawInfo := winsys.RunZeroTierCli("-j", "info")
	if json.Unmarshal([]byte(rawInfo), &info) != nil || info.Online == nil {
		r.Diagnosis.NodeCheck = networkReadFailure(rawInfo)
		r.Error = "无法读取 ZeroTier 节点状态"
	} else {
		r.Diagnosis.NodeCheck = "ok"
		r.Address, r.Online, r.Version = info.Address, *info.Online, info.Version
	}
	rawNetworks := winsys.RunZeroTierCli("-j", "listnetworks")
	items, err := parseNetworks(rawNetworks)
	if err != nil {
		r.Diagnosis.NetworkCheck = networkReadFailure(rawNetworks)
		if r.Error == "" {
			r.Error = "无法读取 ZeroTier 网络列表"
		}
	} else {
		r.Diagnosis.NetworkCheck = "ok"
		adapters := zeroTierAdapters()
		for i := range items {
			adapter, err := findNetworkAdapter(items[i].MAC, items[i].PortDeviceName, adapters)
			if err == nil {
				items[i].InterfaceIndex = adapter.index
				items[i].Paused = adapter.disabled
				items[i].CanPause = true
			}
		}
		r.Networks = items
		r.Moons = readNetworkMoons(items, r.Address, winsys.RunZeroTierCli)
		r.ProjectsManual = r.Diagnosis.NodeCheck == "ok" && hasProjectsManualNetwork(items)
		r.LeftNetworks = leftNetworks(items)
	}
	if r.Diagnosis.NodeCheck == "permission" || r.Diagnosis.NetworkCheck == "permission" {
		r.Error += "，请授权读取本机状态"
	}
	return r
}

func readRelaySummary() *relayjournal.Summary {
	dir, err := relayjournal.InstallDir()
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "journal", "status.json"))
	var summary relayjournal.Summary
	if err != nil || json.Unmarshal(raw, &summary) != nil {
		return nil
	}
	return &summary
}

// RefreshRelayStatus requests a local scan from the running service. Regular status reads stay passive.
func (a *App) RefreshRelayStatus() string {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "无法连接 Windows 服务管理器"
	}
	defer windows.CloseServiceHandle(scm)
	name, _ := windows.UTF16PtrFromString(relayjournal.ServiceName)
	service, err := windows.OpenService(scm, name, windows.SERVICE_INTERROGATE)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return "本机中转服务尚未安装"
	}
	if err != nil {
		return "无法访问本机中转服务，请检查服务访问权限"
	}
	defer windows.CloseServiceHandle(service)
	var previous int64
	if summary := readRelaySummary(); summary != nil {
		previous = summary.CheckedAt
	}
	requestedAt := time.Now().UnixMilli()
	var state windows.SERVICE_STATUS
	err = windows.ControlService(service, windows.SERVICE_CONTROL_INTERROGATE, &state)
	if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return "本机中转服务已停止，启用后可重新扫描"
	}
	if err != nil {
		return "本机中转服务未接受扫描请求，请稍后再试"
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	wait := 12 * time.Second
	if previous > 0 {
		// Allow for the service's bounded firewall check and journal checkpoint.
		wait = 35 * time.Second
	}
	var closing <-chan struct{}
	if a.ctx != nil {
		closing = a.ctx.Done()
	}
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	for {
		select {
		case <-ticker.C:
			if summary := readRelaySummary(); summary != nil && summary.CheckedAt > previous && summary.CheckedAt >= requestedAt {
				return ""
			}
		case <-timeout.C:
			return "尚未收到本次扫描结果，盒子会继续自动刷新状态"
		case <-closing:
			return "扫描等待已结束"
		}
	}
}

func relayInstallWarning() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\XTBox\RelayInstall`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer key.Close()
	state, _, _ := key.GetStringValue("State")
	if state == "failed" || state == "conflict" {
		return state
	}
	return ""
}

func (a *App) JoinNetworkMoon(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if !validNetworkID(id) {
		return "网络 ID 无效"
	}
	networkActionMu.Lock()
	defer networkActionMu.Unlock()
	if err := runAdmin("box-zt-moon", []string{id}, 2*time.Minute); err != nil {
		return err.Error()
	}
	return ""
}

func (a *App) SetRelayEnabled(enabled bool) string {
	action := "disable"
	if enabled {
		action = "enable"
	}
	if err := runAdmin("box-relay-service", []string{action}, 3*time.Minute); err != nil {
		return err.Error()
	}
	return ""
}

func setRelayEnabledAdmin(args []string) error {
	if len(args) != 1 || (args[0] != "enable" && args[0] != "disable") {
		return errors.New("无效的中转服务操作")
	}
	dir, err := relayjournal.InstallDir()
	if err != nil {
		return err
	}
	_, err = winsys.RunHidden(2*time.Minute, filepath.Join(dir, "XTBoxRelay.exe"), args[0])
	return err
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
		return errors.New("启动 ZeroTier 服务失败，请检查安装后在诊断修复里重试")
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
