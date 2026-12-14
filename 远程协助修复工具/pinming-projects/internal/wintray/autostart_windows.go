//go:build windows

package wintray

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autoStartState(kind string) (on, locked bool, hint string) {
	name := RunValueName(kind)
	if _, ok := readRun(registry.CURRENT_USER, name); ok {
		return true, false, ""
	}
	if _, ok := readRun(registry.LOCAL_MACHINE, name); ok {
		return true, false, "安装时勾过开机启动。取消时若提示没权限，请用管理员运行一次，或重装时去掉该选项。"
	}
	return false, false, ""
}

func setAutoStart(kind string, on, tray bool) error {
	name := RunValueName(kind)
	if !on {
		_ = deleteRun(registry.CURRENT_USER, name)
		if _, ok := readRun(registry.LOCAL_MACHINE, name); ok {
			if err := deleteRun(registry.LOCAL_MACHINE, name); err != nil {
				return fmt.Errorf("已关掉当前用户自启，但清不掉安装时的开机项（需要管理员）")
			}
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("读不到本程序路径: %w", err)
	}
	cmd := Command(exe, tray)
	if cmd == "" {
		return fmt.Errorf("本程序路径为空")
	}
	return writeRun(registry.CURRENT_USER, name, cmd)
}

func readRun(root registry.Key, name string) (string, bool) {
	k, err := registry.OpenKey(root, runKey, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil || strings.TrimSpace(v) == "" {
		return "", false
	}
	return v, true
}

func writeRun(root registry.Key, name, value string) error {
	k, _, err := registry.CreateKey(root, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

func deleteRun(root registry.Key, name string) error {
	k, err := registry.OpenKey(root, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	err = k.DeleteValue(name)
	if isNotExist(err) {
		return nil
	}
	return err
}

func isNotExist(err error) bool {
	return err == registry.ErrNotExist || (err != nil && strings.Contains(strings.ToLower(err.Error()), "cannot find"))
}
