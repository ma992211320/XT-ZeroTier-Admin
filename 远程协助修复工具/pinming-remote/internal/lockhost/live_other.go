//go:build !windows

package lockhost

import "pinming-remote/internal/session"

// LiveConnectionsCached 非 Windows 桩：让 parse/assemble 测试能在 Linux 上编译。
func LiveConnectionsCached() session.LiveSnapshot {
	return session.LiveSnapshot{}
}
