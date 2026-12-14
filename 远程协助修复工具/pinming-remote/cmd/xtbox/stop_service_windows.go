//go:build windows

package main

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Only explicitly supported product services may be controlled. Re-read the
// machine installation and service executable after elevation; never accept a path.
func stopServiceAdmin(args []string) error {
	if len(args) < 1 {
		return errors.New("服务参数无效")
	}
	spec, ok := boxServiceSpec(args[0])
	if !ok {
		return errors.New("该应用不支持后台服务停止")
	}
	inst := findInstalled(spec.regKey, "")
	if !inst.Found {
		return errors.New("未找到服务对应的安装记录")
	}
	expected := resolveExe(spec.exe, inst)
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(spec.name)
	if err != nil {
		return err
	}
	defer service.Close()
	config, err := service.Config()
	if err != nil {
		return err
	}
	command, err := windows.DecomposeCommandLine(config.BinaryPathName)
	if err != nil || !serviceArgumentMatches(spec, command) || !sameWinPath(command[0], expected) {
		return errors.New("后台服务路径与本机安装不一致，已取消停止")
	}
	// Close UI while the service is still running: print UI beforeClose otherwise
	// reinstalls/restarts a stopped service. Elevated UI also needs an elevated sender.
	var approved map[stopIdentity]bool
	if len(args) > 1 {
		approved, err = parseServiceStopTargets(args[1:])
		if err != nil {
			return err
		}
	}
	processes, known := ownAppProcesses([]string{expected}, approved != nil)
	defer closeStopHandles(processes)
	if !known {
		return errors.New("无法核验当前会话的应用进程")
	}
	if approved != nil {
		for _, p := range processes {
			if !approved[p.identity] {
				return errors.New("应用已重启或进程已变化，请重新确认停止")
			}
		}
		for _, p := range processes {
			if err := windows.TerminateProcess(p.handle, 1); err != nil {
				return fmt.Errorf("无法结束应用窗口：%w", err)
			}
		}
	} else {
		pids := map[uint32]bool{}
		for _, p := range processes {
			pids[p.identity.pid] = true
		}
		queryID := uintptr(stopWindowSequence.Add(1))
		stopWindowQueries.Store(queryID, pids)
		stopEnumWindows.Call(stopWindowCallback, queryID)
		stopWindowQueries.Delete(queryID)
	}
	uiDeadline := time.Now().Add(3 * time.Second)
	for {
		alive := false
		for _, p := range processes {
			status, e := windows.WaitForSingleObject(p.handle, 0)
			if e != nil {
				return e
			}
			if status != windows.WAIT_OBJECT_0 {
				alive = true
			}
		}
		if !alive {
			break
		}
		if time.Now().After(uiDeadline) {
			return errors.New(serviceStopNeedsForce)
		}
		time.Sleep(100 * time.Millisecond)
	}
	status, err := service.Query()
	if err != nil {
		return err
	}
	if status.State == svc.Stopped {
		return nil
	}
	if status.State != svc.StopPending {
		if _, err = service.Control(svc.Stop); err != nil {
			return fmt.Errorf("无法正常停止后台服务：%w", err)
		}
	}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		status, err = service.Query()
		if err != nil {
			return err
		}
		if status.State == svc.Stopped {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("后台服务未在规定时间内停止，请完成正在进行的打印、USB或传输操作后重试；没有强制结束服务")
}
