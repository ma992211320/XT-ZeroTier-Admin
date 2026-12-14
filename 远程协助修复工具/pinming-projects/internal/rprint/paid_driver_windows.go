//go:build windows

package rprint

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"pinming-projects/internal/winsys"
)

var paidDriverSetupMu sync.Mutex

func EnsurePaidDriver() error { return EnsurePaidDriverWithProgress(nil) }

func EnsurePaidDriverWithProgress(progress func(string)) error {
	paidDriverSetupMu.Lock()
	defer paidDriverSetupMu.Unlock()
	// AddRemote/RepairRemote 已由提权界面调用。安装步骤不改账户、队列或计费配置。
	if !winsys.IsAdmin() {
		return fmt.Errorf("自动安装打印组件需要管理员权限，请允许收费打印客户端的管理员权限提示")
	}
	logFile := filepath.Join(DataDir(), "driver-setup.log")
	if err := os.MkdirAll(DataDir(), 0700); err != nil {
		return err
	}
	if st, err := os.Stat(logFile); err == nil && st.Size() > 5<<20 {
		_ = os.Rename(logFile, logFile+".1")
	}
	appendLog := func(message string) {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%s %s\r\n", time.Now().Format("2006-01-02 15:04:05"), message)
			_ = f.Close()
		}
	}
	stage := 0
	run := func(timeout time.Duration, script string) (string, error) {
		stage++
		appendLog(fmt.Sprintf("step=%d start timeout=%s", stage, timeout))
		out, err := winsys.RunPowerShell(timeout, script)
		appendLog(fmt.Sprintf("step=%d result error=%v output=%s", stage, err, out))
		return out, err
	}
	err := preparePaidDriver(run, progress)
	if err != nil {
		appendLog("setup failed: " + err.Error())
	} else {
		appendLog("setup ready")
	}
	return err
}
