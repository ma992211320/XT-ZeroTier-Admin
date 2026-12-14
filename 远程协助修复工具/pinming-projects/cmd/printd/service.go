package main

import (
	"pinming-projects/internal/printsvc"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
)

// fwRule 共享端端口的防火墙规则名。
const fwRule = printsvc.FirewallRule

func spec() printsvc.Spec {
	return printsvc.Spec{
		Name:      rprint.DataDirName,
		Display:   rprint.ProductTitle,
		Desc:      serviceDesc(),
		Channel:   update.ChannelPrinter,
		Version:   AppVersion,
		SetupBase: "print-setup-",
	}
}

func serviceDesc() string {
	switch rprint.PaidRole {
	case "server":
		return rprint.ProductTitle + "：把本机打印机按页收费共享到 ZeroTier 网络"
	case "client":
		return rprint.ProductTitle + "：把收费打印机的打印数据转发到服务端电脑"
	}
	return "XT远程打印：把本机打印机共享到 ZeroTier 网络，并把远程打印机的打印数据转发到对方电脑"
}

func attachParentConsole()   { printsvc.AttachParentConsole() }
func isWindowsService() bool { return printsvc.IsWindowsService() }
func runService() error      { return printsvc.Run(spec(), nil) }
func installService() error  { return printsvc.Install(spec()) }
func uninstallService() error {
	return printsvc.Uninstall(spec())
}
func serviceState() string   { return printsvc.State(spec()) }
func startService() error    { return printsvc.Start(spec()) }
func stopServiceWait() error { return printsvc.StopWait(spec()) }

func newRuntime() *rprint.Runtime {
	return printsvc.NewRuntime(winsys.Hostname(), AppVersion)
}
