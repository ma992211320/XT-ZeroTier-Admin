//go:build windows

package update

import (
	"time"

	"golang.org/x/sys/windows"
)

// WaitForPredecessor 等旧进程退出，再等 Wails 单实例互斥体消失。
// pid<=0 时只等互斥体。任一步失败或超时都直接返回，由调用方照常启动。
func WaitForPredecessor(pid int, mutexName string) {
	if pid > 0 {
		logMsg("等待旧进程退出")
		waitProcess(uint32(pid), 60*time.Second)
	}
	if mutexName != "" {
		logMsg("等待单实例锁释放")
		waitMutexGone(mutexName, 10*time.Second)
	}
}

func waitProcess(pid uint32, timeout time.Duration) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		logMsg("旧进程已不在")
		return
	}
	defer windows.CloseHandle(h)
	ms := uint32(timeout / time.Millisecond)
	ev, err := windows.WaitForSingleObject(h, ms)
	if err != nil {
		logMsg("等旧进程结束异常，继续启动")
		return
	}
	switch ev {
	case windows.WAIT_OBJECT_0:
		logMsg("旧进程已退出")
	case uint32(windows.WAIT_TIMEOUT):
		logMsg("等旧进程超时，继续启动")
	default:
		logMsg("等旧进程结束异常，继续启动")
	}
}

func waitMutexGone(name string, timeout time.Duration) {
	name16, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	deadline := time.Now().Add(timeout)
	for {
		h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name16)
		if err != nil {
			logMsg("单实例锁已释放")
			return
		}
		_ = windows.CloseHandle(h)
		if time.Now().After(deadline) {
			logMsg("等单实例锁超时，继续启动")
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
