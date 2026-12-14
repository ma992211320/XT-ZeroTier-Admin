//go:build windows

package main

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"net"
	"os"
	"path/filepath"
	"pinming-remote/internal/winsys"
	"strings"
	"time"
	"unsafe"
)

func zeroTierAdapters() []networkAdapter {
	var table *windows.MibIfTable2
	if windows.GetIfTable2Ex(0, &table) != nil || table == nil {
		return nil
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table.NumEntries > 65536 {
		return nil
	}
	out := []networkAdapter{}
	for _, r := range unsafe.Slice(&table.Table[0], int(table.NumEntries)) {
		if r.PhysicalAddressLength != 6 || !strings.Contains(strings.ToLower(windows.UTF16ToString(r.Description[:])), "zerotier") {
			continue
		}
		out = append(out, networkAdapter{mac: net.HardwareAddr(r.PhysicalAddress[:6]).String(), guid: r.InterfaceGuid.String(), disabled: r.AdminStatus == 2})
	}
	return out
}
func (a *App) SetNetworkPaused(id string, paused bool) string {
	if !validNetworkID(id) {
		return "网络 ID 无效"
	}
	networkActionMu.Lock()
	defer networkActionMu.Unlock()
	action := "resume"
	if paused {
		action = "pause"
	}
	if err := runAdmin("box-zt-pause", []string{strings.ToLower(id), action}, 2*time.Minute); err != nil {
		return err.Error()
	}
	return ""
}
func pauseNetworkAdmin(args []string) error {
	if len(args) != 2 || !validNetworkID(args[0]) || (args[1] != "pause" && args[1] != "resume") {
		return errors.New("网络操作参数无效")
	}
	// Resolve the network's MAC from ZeroTier, then require exactly one ZeroTier adapter.
	items, err := parseNetworks(winsys.RunZeroTierCli("-j", "listnetworks"))
	if err != nil {
		return err
	}
	mac := ""
	for _, n := range items {
		if strings.EqualFold(n.ID, args[0]) {
			mac = n.MAC
			break
		}
	}
	if !validNetworkMAC(mac) {
		return errors.New("未找到该网络的虚拟网卡，不会退出网络或改动其他网卡")
	}
	adapter, err := findNetworkAdapter(mac, zeroTierAdapters())
	if err != nil {
		return err
	}
	paused := args[1] == "pause"
	if adapter.disabled == paused {
		return nil
	}
	verb := "Enable-NetAdapter"
	if paused {
		verb = "Disable-NetAdapter"
	}
	// GUID and MAC are validated again in the elevated script; no user-provided name is executed.
	script := fmt.Sprintf(`$ErrorActionPreference='Stop';$a=@(Get-NetAdapter -IncludeHidden | Where-Object {([guid]$_.InterfaceGuid) -eq [guid]'%s' -and $_.InterfaceDescription -like '*ZeroTier*' -and $_.MacAddress.Replace('-',':') -eq '%s'});if($a.Count -ne 1){throw 'ZeroTier adapter not uniquely found'};%s -InputObject $a[0] -Confirm:$false -ErrorAction Stop`, adapter.guid, strings.ToLower(mac), verb)
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err = winsys.RunHidden(40*time.Second, powershell, "-NoProfile", "-NonInteractive", "-Command", script); err != nil {
		return errors.New("暂停/恢复失败，网络配置保留；请检查 Windows 虚拟网卡状态")
	}
	for i := 0; i < 10; i++ {
		for _, current := range zeroTierAdapters() {
			if current.guid == adapter.guid && current.disabled == paused {
				return nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("操作已提交，网卡状态尚未确认，请刷新后重试")
}
func (a *App) UnlockNetworkRemoval() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.networkRemovalUntil = time.Now().Add(time.Minute)
	return ""
}
func (a *App) LockNetworkRemoval() { a.mu.Lock(); a.networkRemovalUntil = time.Time{}; a.mu.Unlock() }
func (a *App) consumeNetworkRemovalUnlock() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	ok := time.Now().Before(a.networkRemovalUntil)
	a.networkRemovalUntil = time.Time{}
	return ok
}
