package main

import (
	"runtime"

	"golang.org/x/sys/windows"
)

const (
	threadModeBackgroundBegin = 0x00010000
	threadModeBackgroundEnd   = 0x00020000
)

var procSetThreadPriority = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadPriority")

// scanBackground 把当前 goroutine 钉在一个系统线程上并切到后台模式（磁盘和 CPU 都让给前台），
// 返回的函数恢复原优先级并解除绑定。后台模式只能由线程自己开关，所以必须钉住线程。
func scanBackground() func() {
	runtime.LockOSThread()
	h, _ := windows.GetCurrentThread()
	if r, _, _ := procSetThreadPriority.Call(uintptr(h), threadModeBackgroundBegin); r == 0 {
		return runtime.UnlockOSThread
	}
	return func() {
		procSetThreadPriority.Call(uintptr(h), threadModeBackgroundEnd)
		runtime.UnlockOSThread()
	}
}
