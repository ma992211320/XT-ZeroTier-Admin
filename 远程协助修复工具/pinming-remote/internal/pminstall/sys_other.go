//go:build !windows

package pminstall

import "pinming-remote/internal/pmpath"

func fileVersion(string) string { return "" }

func listProcessImages() []string { return nil }

func listUninstall() []UninstallEntry { return nil }

func logicalDrives() []string { return pmpath.LogicalDrives() }

func shortcutDirs() []string { return nil }

func defaultVolumeOK(path string) bool {
	vol := volumeName(path)
	if vol == "" || vol == `\\` {
		// Unix 路径视为在线；UNC / 纯盘符由测试注入 VolumeOK。
		return vol == ""
	}
	return false
}
