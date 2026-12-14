package meshdesk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"pinming-remote/internal/meshcorecheck"
)

// Do not expose config.yaml: it contains the controller secret. These are only
// identity metadata and the bounded, current-session log/error captured by us.
func (a *App) CoreStartupDiagnostics() string {
	exe, _ := os.Executable()
	status := a.ApplicationProtectionStatus()
	backend := status.Version
	if backend == "" {
		backend = "未知：旧后台尚未提供版本标识"
	}
	state, _ := json.MarshalIndent(status, "", "  ")
	clash, _ := json.MarshalIndent(a.ClashCoordinationStatus(), "", "  ")
	current := meshcorecheck.SessionTail(filepath.Join(coreHome(), "core.log"))
	failure, err := os.ReadFile(filepath.Join(coreHome(), "startup-error.txt"))
	if err != nil {
		failure = []byte("尚无本次启动失败文件：" + err.Error())
	}
	if len(failure) > 48*1024 {
		failure = failure[len(failure)-48*1024:]
	}
	address, _ := os.ReadFile(filepath.Join(coreHome(), "tun-address.json"))
	return fmt.Sprintf("窗口版本：%s\n窗口路径：%s\n后台版本：%s\n后台 PID：%d\n后台路径：%s\n后台状态时间：%s\n\n保护状态：\n%s\n\nTUN 地址选择与占用记录：\n%s\n\n最近启动失败文件（可能保留上次失败，请核对时间与版本）：\n%s\n\n最近保留的 XT 内核会话日志（核对时间；Clash 接管时不新增）：\n%s", AppVersion, exe, backend, status.WatchPID, status.Executable, status.UpdatedAt, append(state, append([]byte("\n\nClash 自动协调：\n"), clash...)...), address, failure, current)
}
