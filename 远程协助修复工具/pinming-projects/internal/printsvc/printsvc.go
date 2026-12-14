// Package printsvc XT远程打印两个版本（Win10 版、Win7 版）共用的 Windows 服务外壳：
// 注册/卸载/启停服务、服务主循环、服务日志、自动更新。
// Win7 版要用 Go 1.20 编译，这里只能用 Go 1.20 有的东西。
package printsvc

import (
	"os"
	"path/filepath"

	"pinming-projects/internal/rprint"
)

// Spec 一个版本的服务参数。
type Spec struct {
	Name      string // 服务名
	Display   string // 服务显示名
	Desc      string
	Channel   string // 自动更新渠道（update.ChannelPrinter / ChannelPrinter7）
	Version   string
	SetupBase string // 自动更新时安装包改成的 ASCII 文件名前缀，如 print-setup-
	// SetupOnly 只从安装包升级。Win7 版和 Win10 版共用一个安装包（安装时按系统选），
	// 但绿色版只有 Win10 的，Win7 版不能拿绿色版换自己。
	SetupOnly bool
}

// FirewallRule 共享端端口的防火墙规则名，每个版本各一个。
const FirewallRule = rprint.FirewallRuleName

// NewRuntime 服务里常驻的部分。
func NewRuntime(name, version string) *rprint.Runtime {
	return &rprint.Runtime{
		CfgPath: rprint.ConfigPath(),
		Spool:   rprint.NewSpooler(),
		Log:     rprint.NewJobLog(rprint.JobLogPath()),
		Name:    name,
		Version: version,
		PDF:     rprint.NewPDFPrinter(),
	}
}

func updateDir() string { return filepath.Join(rprint.DataDir(), "update") }

// Hostname 机器名。
func Hostname() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "未知主机"
}
