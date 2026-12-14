//go:build !windows

package printsvc

import (
	"errors"

	"pinming-projects/internal/rprint"
)

// 非 Windows 上的空实现：只为让整个模块能在开发机上编译和测试。

var errNotWindows = errors.New("远程打印只支持 Windows")

func AttachParentConsole()                                   {}
func IsWindowsService() bool                                 { return false }
func Run(Spec, func(*rprint.Runtime, <-chan struct{})) error { return errNotWindows }
func Install(Spec) error                                     { return errNotWindows }
func Uninstall(Spec) error                                   { return errNotWindows }
func State(Spec) string                                      { return "不适用（非 Windows）" }
func Start(Spec) error                                       { return errNotWindows }
func StopWait(Spec) error                                    { return nil }
func TryUpdate(Spec, *rprint.Runtime, bool) (string, error)  { return "", errNotWindows }
func LaunchDetachedScript(string, string) error              { return errNotWindows }

// BelowWin10 非 Windows 平台按新系统算。
func BelowWin10() bool { return false }
