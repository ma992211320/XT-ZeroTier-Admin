//go:build windows

package main

import (
	"golang.org/x/sys/windows"
	"pinming-remote/internal/winsys"
	"unsafe"
)

func readRunningProcesses() ([]runningProcess, bool) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, false
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	err = windows.Process32First(snapshot, &entry)
	if err == windows.ERROR_NO_MORE_FILES {
		return []runningProcess{}, true
	}
	if err != nil {
		return nil, false
	}
	out := []runningProcess{}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	for err == nil {
		p := runningProcess{name: windows.UTF16ToString(entry.ExeFile[:])}
		handle, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if e == nil {
			n := uint32(len(buf))
			if windows.QueryFullProcessImageName(handle, 0, &buf[0], &n) == nil {
				p.path = windows.UTF16ToString(buf[:n])
				p.readable = true
			}
			windows.CloseHandle(handle)
		}
		out = append(out, p)
		err = windows.Process32Next(snapshot, &entry)
	}
	return out, err == windows.ERROR_NO_MORE_FILES
}

// RunningApps reads local processes only; it neither launches apps nor contacts the website.
func (a *App) RunningApps() RunningSnapshot {
	a.mu.Lock()
	catalog := make([]catalogApp, 0, len(a.catalog))
	for _, c := range a.catalog {
		catalog = append(catalog, c)
	}
	a.mu.Unlock()
	processes, ok := readRunningProcesses()
	result := RunningSnapshot{OK: ok, Apps: []AppRunningState{}}
	if !ok {
		return result
	}
	for _, c := range catalog {
		if c.ManagementOnly || c.Blocked != "" {
			continue
		}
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
		if len(paths) == 0 {
			continue
		}
		running, known := runningForPaths(paths, processes)
		if c.Key == "zerotier" {
			service, exists := winsys.ServiceStatus("ZeroTierOneService")
			if exists {
				running = service == "Running"
				known = true
			}
		}
		result.Apps = append(result.Apps, AppRunningState{Key: c.Key, Running: running, Known: known})
	}
	return result
}
