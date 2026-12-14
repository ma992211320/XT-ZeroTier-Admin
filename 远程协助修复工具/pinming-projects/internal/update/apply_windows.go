//go:build windows

package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// RestartSelf 直接拉起新 exe，带 --wait-pid，由新进程等旧窗口和单实例锁。
// 不再写 cmd/PowerShell：中文路径、作业对象、策略拦脚本都会让监视脚本静默死掉。
func RestartSelf(exe string) error {
	abs, err := filepath.Abs(exe)
	if err != nil {
		return err
	}
	pid := os.Getpid()
	logMsg(fmt.Sprintf("RestartSelf pid=%d", pid))
	if err := startSelf(abs, pid); err != nil {
		logMsg("RestartSelf 失败: " + err.Error())
		return err
	}
	return nil
}

func startSelf(exe string, pid int) error {
	args := WaitPIDArgs(pid)
	flags := uint32(windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS | windows.CREATE_BREAKAWAY_FROM_JOB)
	if err := startSelfFlags(exe, args, flags); err == nil {
		logMsg("已拉起新进程（BREAKAWAY）")
		return nil
	}
	if err := startSelfFlags(exe, args, windows.CREATE_NEW_PROCESS_GROUP|windows.DETACHED_PROCESS); err != nil {
		return err
	}
	logMsg("已拉起新进程")
	return nil
}

func startSelfFlags(exe string, args []string, flags uint32) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: flags,
	}
	return cmd.Start()
}
