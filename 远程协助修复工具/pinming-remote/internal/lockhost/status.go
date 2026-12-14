//go:build windows

package lockhost

import (
	"os"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/gbk"
	"pinming-remote/internal/model"
	"pinming-remote/internal/winsys"
)

var (
	rxNetLine = regexp.MustCompile(`listnetworks\s+\S+`)
	rxIPv4    = regexp.MustCompile(`(\d{1,3}(?:\.\d{1,3}){3})/\d+`)
	rxListen  = regexp.MustCompile(`^\s*TCP\s+(\S+):(7799|7800)\s+\S+\s+LISTENING`)
)

// CollectStatus 采集锁主机运行状态（/status），对应 PS 版 Get-HostRuntimeStatus。
func CollectStatus() model.Status {
	st := model.Status{
		PmAgent:     true,
		Kind:        "status",
		GeneratedAt: time.Now().Format(isoLayout),
		Host:        computerName(),
		ZeroTier:    model.ZeroTierStatus{Networks: []string{}, AdapterIPs: []string{}},
		Pinming:     model.PinmingStatus{Processes: []model.ProcessInfo{}, Listen: []string{}},
	}

	if s, ok := winsys.ServiceStatus("ZeroTierOneService"); ok {
		st.ZeroTier.Service = &s
	}
	if info := winsys.RunZeroTierCli("info"); info != "" {
		st.ZeroTier.Info = &info
	}
	if nets := winsys.RunZeroTierCli("listnetworks"); nets != "" {
		for _, ln := range strings.Split(nets, "\n") {
			ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
			if rxNetLine.MatchString(ln) && !strings.Contains(ln, "<nwid>") {
				st.ZeroTier.Networks = append(st.ZeroTier.Networks, ln)
				if m := rxIPv4.FindStringSubmatch(ln); m != nil {
					st.ZeroTier.AdapterIPs = appendUnique(st.ZeroTier.AdapterIPs, m[1])
				}
			}
		}
	}
	if len(st.ZeroTier.AdapterIPs) == 0 {
		st.ZeroTier.AdapterIPs = winsys.ZeroTierAdapterIPs()
		if st.ZeroTier.AdapterIPs == nil {
			st.ZeroTier.AdapterIPs = []string{}
		}
	}

	if s, ok := winsys.ServiceStatus("PMNetService"); ok {
		st.Pinming.Service = &s
	}
	st.Pinming.Processes = pinmingProcesses()
	st.Pinming.Listen = listenPorts()
	st.Pinming.Loopback7799 = winsys.TestTCP("127.0.0.1", "7799", 800*time.Millisecond)
	st.Pinming.Loopback7800 = winsys.TestTCP("127.0.0.1", "7800", 800*time.Millisecond)

	if p := winsys.ZeroTierNetworkCategory(); p != "" {
		st.Firewall.ZtProfile = &p
	}
	return st
}

func computerName() string {
	if n := os.Getenv("COMPUTERNAME"); n != "" {
		return n
	}
	n, _ := os.Hostname()
	return n
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// pinmingProcesses 枚举 PMNetService / PMNetServer 进程及其内存占用。
func pinmingProcesses() []model.ProcessInfo {
	out := []model.ProcessInfo{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return out
	}
	for {
		exe := windows.UTF16ToString(pe.ExeFile[:])
		base := strings.TrimSuffix(strings.ToLower(exe), ".exe")
		if base == "pmnetservice" || base == "pmnetserver" {
			out = append(out, model.ProcessInfo{
				Name:  strings.TrimSuffix(exe, ".exe"),
				PID:   int(pe.ProcessID),
				MemKB: processMemKB(pe.ProcessID),
			})
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return out
}

// processMemoryCounters 对应 Win32 PROCESS_MEMORY_COUNTERS。
type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var procGetProcessMemoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

func processMemKB(pid uint32) int {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var pmc processMemoryCounters
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB))
	if r == 0 {
		return 0
	}
	return int(pmc.WorkingSetSize / 1024)
}

// listenPorts 用 netstat 找 7799/7800 的监听地址（对应 Get-NetTCPConnection）。
func listenPorts() []string {
	out := []string{}
	raw, err := runHidden("netstat", "-ano", "-p", "TCP")
	if err != nil && len(raw) == 0 {
		return out
	}
	for _, ln := range strings.Split(gbk.Decode(raw), "\n") {
		if m := rxListen.FindStringSubmatch(strings.TrimRight(ln, "\r")); m != nil {
			out = appendUnique(out, m[1]+":"+m[2])
		}
	}
	return out
}
