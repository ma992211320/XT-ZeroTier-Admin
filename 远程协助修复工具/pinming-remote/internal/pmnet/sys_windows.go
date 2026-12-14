//go:build windows

package pmnet

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func runningPmNet() string {
	for _, p := range listProcessImages() {
		if strings.EqualFold(filepath.Base(p), "PmNet.exe") && !isAuxTool(p) {
			return p
		}
	}
	return ""
}

func processRunning(exe string) bool {
	want, err := filepath.Abs(exe)
	if err != nil {
		want = exe
	}
	for _, p := range listProcessImages() {
		if strings.EqualFold(filepath.Clean(p), filepath.Clean(want)) {
			return true
		}
		if strings.EqualFold(filepath.Base(p), "PmNet.exe") && sameDir(p, exe) {
			return true
		}
	}
	return false
}

func sameDir(a, b string) bool {
	return strings.EqualFold(filepath.Clean(filepath.Dir(a)), filepath.Clean(filepath.Dir(b)))
}

func listProcessImages() []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}
	var out []string
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, "PmNet.exe") {
			if img := processImage(pe.ProcessID); img != "" {
				out = append(out, img)
			}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return out
}

func processImage(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [windows.MAX_PATH]uint16
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func fileVersion(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return ""
	}
	var info *windows.VS_FIXEDFILEINFO
	var infolen uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&info), &infolen); err != nil || info == nil {
		return ""
	}
	ms, ls := info.FileVersionMS, info.FileVersionLS
	return formatVer(ms>>16, ms&0xffff, ls>>16, ls&0xffff)
}

func formatVer(a, b, c, d uint32) string {
	return itoa(a) + "." + itoa(b) + "." + itoa(c) + "." + itoa(d)
}

func itoa(v uint32) string {
	if v == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func pingHost(host string) bool {
	cmd := exec.Command("ping", "-n", "1", "-w", "1000", host)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run() == nil
}
