//go:build windows

package elevate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// IsElevated 当前进程是否已是管理员（是则调用方可直接干活，不必再弹 UAC）。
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

	// SW_HIDE：子进程只跑任务不开窗口，但 UAC 确认框照常弹出
	if err := windows.ShellExecute(0, verb, file, params, cwd, windows.SW_HIDE); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return Result{}, errors.New("已取消 UAC 管理员确认，操作未执行")
		}
		return Result{}, fmt.Errorf("以管理员身份启动失败: %w", err)
	}
	return waitResult(resultPath, timeout)
}

// Launch 以管理员身份启动另一个程序（如安装包），不等待它结束。
// exec.Command 走 CreateProcess，遇到要求管理员的程序会直接失败（错误 740），所以这里用 ShellExecute。
func Launch(file string, args []string) error {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	parts := make([]string, 0, len(args))
	for _, a := range args {
		parts = append(parts, quote(a))
	}
	params, err := windows.UTF16PtrFromString(strings.Join(parts, " "))
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, f, params, nil, windows.SW_SHOWNORMAL); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("已取消 UAC 管理员确认")
		}
		return err
	}
	return nil
}
