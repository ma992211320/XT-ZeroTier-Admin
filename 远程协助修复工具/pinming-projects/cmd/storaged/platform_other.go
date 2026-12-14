//go:build !windows

package main

import "errors"

// 非 Windows 上的空实现：只为让整个模块能在开发机上编译和测试，
// 储存端本身只支持 Windows。

var errNotWindows = errors.New("储存端只支持 Windows")

func restrictToAdmins(string) {}

func repairBootstrapACL() error { return nil }

func discardUnreadableBootstrap() error { return nil }

func attachParentConsole() {}

func runService() error       { return errNotWindows }
func installService() error   { return errNotWindows }
func uninstallService() error { return errNotWindows }
func startService() error     { return errNotWindows }
func stopService() error      { return errNotWindows }
func stopServiceWait() error  { return nil }
func serviceState() string    { return "不适用（非 Windows）" }
func isWindowsService() bool  { return false }

func maybeReopenUIAfterUpdate() {}
