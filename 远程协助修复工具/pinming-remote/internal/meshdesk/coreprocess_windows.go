package meshdesk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Reap only an orphan using this candidate's exact executable path. A process
// with a live parent belongs to another running launcher and is never stolen.
func reapOrphanedCore() error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return fmt.Errorf("读取旧内核进程失败：%w", err)
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err = windows.Process32First(snapshot, &entry); err != nil {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return nil
		}
		return err
	}
	all := map[uint32]bool{}
	var cores []windows.ProcessEntry32
	for {
		all[entry.ProcessID] = true
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), coreExeName) {
			cores = append(cores, entry)
		}
		if err = windows.Process32Next(snapshot, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			return err
		}
	}
	for _, process := range cores {
		handle, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, process.ProcessID)
		if e != nil {
			if errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
				continue
			}
			return fmt.Errorf("无法核对旧内核 PID %d 的归属：%w", process.ProcessID, e)
		}
		buffer := make([]uint16, 32768)
		length := uint32(len(buffer))
		e = windows.QueryFullProcessImageName(handle, 0, &buffer[0], &length)
		if e != nil {
			windows.CloseHandle(handle)
			return e
		}
		path := windows.UTF16ToString(buffer[:length])
		if !strings.EqualFold(filepath.Clean(path), filepath.Clean(coreExe())) {
			windows.CloseHandle(handle)
			continue
		}
		if all[process.ParentProcessID] && process.ParentProcessID != uint32(os.Getpid()) {
			windows.CloseHandle(handle)
			return fmt.Errorf("旧内核 PID %d 的启动进程 PID %d 仍在运行（%s）；请先运行 Stop-XT-Conflicts.cmd", process.ProcessID, process.ParentProcessID, path)
		}
		e = windows.TerminateProcess(handle, 1)
		if e == nil {
			var result uint32
			result, e = windows.WaitForSingleObject(handle, 5000)
			if e == nil && result != windows.WAIT_OBJECT_0 {
				e = fmt.Errorf("等待旧内核退出超时")
			}
		}
		windows.CloseHandle(handle)
		if e != nil {
			return fmt.Errorf("回收本包残留内核 PID %d 失败：%w", process.ProcessID, e)
		}
		watchLog(fmt.Sprintf("已回收本包残留内核 PID %d", process.ProcessID))
	}
	return nil
}
