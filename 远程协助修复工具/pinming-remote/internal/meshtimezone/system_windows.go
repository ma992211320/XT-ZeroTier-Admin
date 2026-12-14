package meshtimezone

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"pinming-remote/internal/winsys"
)

type WindowsSystem struct{}

func (WindowsSystem) Current() (State, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return State{}, err
	}
	defer k.Close()
	id, _, err := k.GetStringValue("TimeZoneKeyName")
	if err != nil {
		return State{}, err
	}
	disabled, _, err := k.GetIntegerValue("DynamicDaylightTimeDisabled")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return State{}, err
	}
	state := State{ID: strings.TrimRight(id, "\x00"), DSTDisabled: disabled != 0}
	if !state.Valid() {
		return State{}, fmt.Errorf("系统时区标识无效，未修改")
	}
	return state, nil
}
func (s WindowsSystem) Set(target State) error {
	if !target.Valid() {
		return fmt.Errorf("无效 Windows 时区标识")
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Time Zones\`+target.ID, registry.READ|registry.WOW64_64KEY)
	if err != nil {
		return fmt.Errorf("本机不存在该时区 %s：%w", target.ID, err)
	}
	k.Close()
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	id := target.ID
	if target.DSTDisabled {
		id += "_dstoff"
	}
	output, err := winsys.RunHidden(10*time.Second, filepath.Join(system, "tzutil.exe"), "/s", id)
	if err != nil {
		return fmt.Errorf("设置 Windows 时区失败（可能缺少更改时区权限）：%w；%s", err, strings.TrimSpace(output))
	}
	actual, err := s.Current()
	if err != nil {
		return err
	}
	if actual != target {
		return fmt.Errorf("Windows 时区写入后校验失败")
	}
	return nil
}
