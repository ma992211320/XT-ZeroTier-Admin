//go:build windows

package main

import (
	"golang.org/x/sys/windows"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type StopAppResult struct {
	Stopped    bool   `json:"stopped"`
	NeedsForce bool   `json:"needsForce"`
	Message    string `json:"message"`
}
type stopProcess struct {
	handle   windows.Handle
	identity stopIdentity
}

func stopPaths(c catalogApp) []string {
	paths := []string{}
	stable := findInstalled(c.RegKey, c.RegName)
	if stable.Found {
		paths = append(paths, resolveExe(c.ExeName, stable))
	}
	if c.separateBeta() {
		beta := findInstalled(c.BetaRegKey, "")
		if beta.Found {
			paths = append(paths, resolveExe(c.exeFor("beta"), beta))
		}
	}
	return paths
}
func ownAppProcesses(paths []string, force bool) ([]stopProcess, bool) {
	var session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) != nil {
		return nil, false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, false
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	err = windows.Process32First(snap, &entry)
	out := []stopProcess{}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	uncertain := false
	for err == nil {
		possible := false
		name := windows.UTF16ToString(entry.ExeFile[:])
		for _, path := range paths {
			if path != "" && strings.EqualFold(path[strings.LastIndexAny(path, `\/`)+1:], name) {
				possible = true
				break
			}
		}
		var sessionID uint32
		if possible && entry.ProcessID != windows.GetCurrentProcessId() && windows.ProcessIdToSessionId(entry.ProcessID, &sessionID) == nil && sessionID == session {
			flags := uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE)
			if force {
				flags |= windows.PROCESS_TERMINATE
			}
			handle, e := windows.OpenProcess(flags, false, entry.ProcessID)
			if e != nil {
				uncertain = true
			} else {
				n := uint32(len(buf))
				matched := false
				if windows.QueryFullProcessImageName(handle, 0, &buf[0], &n) != nil {
					uncertain = true
				} else {
					actual := windows.UTF16ToString(buf[:n])
					for _, path := range paths {
						if path != "" && sameWinPath(actual, path) {
							matched = true
							break
						}
					}
				}
				var created, exit, kernel, user windows.Filetime
				if matched && windows.GetProcessTimes(handle, &created, &exit, &kernel, &user) == nil {
					out = append(out, stopProcess{handle, stopIdentity{entry.ProcessID, uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}})
				} else {
					if matched {
						uncertain = true
					}
					windows.CloseHandle(handle)
				}
			}
		}
		err = windows.Process32Next(snap, &entry)
	}
	return out, err == windows.ERROR_NO_MORE_FILES && !uncertain
}

var stopWindowQueries sync.Map
var stopWindowSequence atomic.Uint64
var stopUser32 = windows.NewLazySystemDLL("user32.dll")
var stopEnumWindows = stopUser32.NewProc("EnumWindows")
var stopWindowPID = stopUser32.NewProc("GetWindowThreadProcessId")
var stopPostMessage = stopUser32.NewProc("PostMessageW")
var stopWindowCallback = windows.NewCallback(func(hwnd, lparam uintptr) uintptr {
	value, ok := stopWindowQueries.Load(lparam)
	if !ok {
		return 1
	}
	pids := value.(map[uint32]bool)
	var pid uint32
	stopWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pids[pid] {
		stopPostMessage.Call(hwnd, 0x0010, 0, 0)
	}
	return 1
})

func closeStopHandles(processes []stopProcess) {
	for _, p := range processes {
		windows.CloseHandle(p.handle)
	}
}

func (a *App) StopApp(key string, force bool) StopAppResult {
	c, err := a.app(key)
	if err != nil {
		return StopAppResult{Message: err.Error()}
	}
	if c.Key == "zerotier" || strings.EqualFold(c.Key, "xtbox") {
		return StopAppResult{Message: "基础网络服务不能在普通应用中停止，请使用网络管理的暂停连接"}
	}
	if c.ManagementOnly || c.Blocked != "" {
		return StopAppResult{Message: "当前仅允许卸载本机副本"}
	}
	if !a.claim(key, "stop") {
		return StopAppResult{Message: "该应用正在处理其他操作，请稍候"}
	}
	defer a.setBusy(key, "")
	paths := stopPaths(c)
	if len(paths) == 0 {
		return StopAppResult{Message: "未找到本机安装的应用"}
	}
	_, serviceSupported := boxServiceSpec(key)
	if serviceSupported && !force {
		if err := runAdmin("box-app-stop-service", []string{key}, time.Minute); err != nil {
			if err.Error() != serviceStopNeedsForce {
				return StopAppResult{Message: "后台服务停止失败：" + err.Error()}
			}
		}
	}
	processes, ok := ownAppProcesses(paths, force && !serviceSupported)
	defer closeStopHandles(processes)
	if !ok {
		return StopAppResult{Message: "无法确认本机进程状态，请重试"}
	}
	if len(processes) == 0 {
		if serviceSupported {
			if err := runAdmin("box-app-stop-service", []string{key}, time.Minute); err != nil {
				return StopAppResult{Message: "后台服务停止失败：" + err.Error()}
			}
			return StopAppResult{Stopped: true, Message: "应用窗口和后台服务已停止"}
		}
		return StopAppResult{Message: "当前会话中没有可停止的进程；若显示仍在运行，可能属于其他会话或系统服务"}
	}
	if force {
		a.mu.Lock()
		approval := a.pendingStops[key]
		delete(a.pendingStops, key)
		token := a.token
		a.mu.Unlock()
		identities := make([]stopIdentity, 0, len(processes))
		for _, p := range processes {
			identities = append(identities, p.identity)
		}
		if !forceStopAllowed(approval, token, time.Now(), identities) {
			return StopAppResult{Message: "强制停止确认失效或应用已重启，请重新操作停止运行"}
		}
		if serviceSupported {
			args := []string{key, "force"}
			for _, id := range identities {
				args = append(args, stopIdentityArg(id))
			}
			if err := runAdmin("box-app-stop-service", args, time.Minute); err != nil {
				return StopAppResult{Message: err.Error()}
			}
		} else {
			for _, p := range processes {
				if windows.TerminateProcess(p.handle, 1) != nil {
					return StopAppResult{Message: "无法结束应用，请在应用内退出"}
				}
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
	deadline := time.Now().Add(3 * time.Second)
	left := map[stopIdentity]bool{}
	for {
		left = map[stopIdentity]bool{}
		for _, p := range processes {
			status, _ := windows.WaitForSingleObject(p.handle, 0)
			if status != windows.WAIT_OBJECT_0 {
				left[p.identity] = true
			}
		}
		if len(left) == 0 {
			if serviceSupported {
				if err := runAdmin("box-app-stop-service", []string{key}, time.Minute); err != nil {
					return StopAppResult{Message: "后台服务停止失败：" + err.Error()}
				}
			}
			return StopAppResult{Stopped: true, Message: "应用已停止"}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if force {
		return StopAppResult{Message: "停止请求已提交，请稍后刷新运行状态"}
	}
	a.mu.Lock()
	if a.pendingStops == nil {
		a.pendingStops = map[string]stopApproval{}
	}
	a.pendingStops[key] = stopApproval{time.Now().Add(time.Minute), a.token, left}
	a.mu.Unlock()
	return StopAppResult{NeedsForce: true, Message: "应用仍在运行，可能等待保存确认或已缩到托盘。可在应用内退出，或确认强制停止。"}
}
