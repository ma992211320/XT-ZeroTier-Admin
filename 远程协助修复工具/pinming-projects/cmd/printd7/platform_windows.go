//go:build windows

package main

import (
	"golang.org/x/sys/windows"

	"pinming-projects/internal/printsvc"
	"pinming-projects/internal/winsys"
)

func openBrowser(url string) error {
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(url), nil, nil, windows.SW_SHOWNORMAL)
}

func showError(msg string) {
	windows.MessageBox(0, windows.StringToUTF16Ptr(msg), windows.StringToUTF16Ptr("XT远程打印"), windows.MB_OK|windows.MB_ICONERROR)
}

func ensureFirewall(port int) error {
	return winsys.EnsureFirewallRule(printsvc.FirewallRule, port, "TCP", "LocalSubnet")
}

func removeFirewall() { _ = winsys.RemoveFirewallRule(printsvc.FirewallRule) }
