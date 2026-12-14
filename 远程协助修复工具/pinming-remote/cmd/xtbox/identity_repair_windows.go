package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func (a *App) OpenIdentityRepair() string {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX64, 0)
	if err != nil {
		return "无法确定本机程序目录"
	}
	dir := filepath.Join(base, "XTBoxIdentityRepair")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "找不到身份权限工具，请用 XT盒子安装包修复安装。"
	}
	helper := filepath.Join(dir, "XTBoxIdentityRepair.exe")
	info, err = os.Lstat(helper)
	if err != nil || !info.Mode().IsRegular() {
		return "找不到身份权限工具，请用 XT盒子安装包修复安装。"
	}
	if err := openPath(helper); err != nil {
		return "未能打开身份权限工具：" + err.Error()
	}
	return ""
}
