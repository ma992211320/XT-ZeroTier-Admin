//go:build windows

package elevate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// IsElevated 当前进程是否已是管理员。
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// Run 弹一次 UAC，让管理员身份的自身执行 task，并等待它写出结果文件。
func Run(task string, args []string, timeout time.Duration) (Result, error) {
	exe, err := os.Executable()
	if err != nil {
		return Result{}, err
	}
	resultPath := filepath.Join(os.TempDir(), fmt.Sprintf("pm-elevate-%d.json", time.Now().UnixNano()))
	_ = os.Remove(resultPath)
	defer os.Remove(resultPath)

	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return Result{}, err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return Result{}, err
	}
	params, err := windows.UTF16PtrFromString(commandLine(task, resultPath, args))
	if err != nil {
		return Result{}, err
	}
	cwd, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return Result{}, err
	}

	if err := windows.ShellExecute(0, verb, file, params, cwd, windows.SW_HIDE); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return Result{}, errors.New("已取消 UAC 管理员确认，需要管理员权限才能安装或加入网络")
		}
		return Result{}, fmt.Errorf("以管理员身份启动失败: %w", err)
	}
	return waitResult(resultPath, timeout)
}
