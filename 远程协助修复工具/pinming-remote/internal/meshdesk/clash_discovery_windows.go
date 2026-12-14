package meshdesk

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"pinming-remote/internal/meshclash"
)

type clashProcess struct {
	PID  uint32
	Path string
	Args []string
}
type clashAttempt struct {
	Source    string `json:"source"`
	Transport string `json:"transport"`
	Target    string `json:"target"`
	Result    string `json:"result"`
}

func clashRunningProcess() clashProcess {
	processes, _ := runningProcesses()
	for _, p := range processes {
		if strings.EqualFold(p.Name, "verge-mihomo.exe") && p.Path != "" {
			args, _ := nativeProcessArgs(p.PID)
			return clashProcess{PID: p.PID, Path: p.Path, Args: args}
		}
	}
	return clashProcess{}
}

// Read the native, length-bounded command line from the kernel. This works for
// service-mode cores too; no PowerShell/CIM output or complete args are logged.
func nativeProcessArgs(pid uint32) ([]string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	var size uint32
	_ = windows.NtQueryInformationProcess(h, 60, nil, 0, &size)
	if size < 16 || size > 1<<20 {
		return nil, fmt.Errorf("核心启动参数不可读取")
	}
	data := make([]byte, size)
	if err = windows.NtQueryInformationProcess(h, 60, unsafe.Pointer(&data[0]), size, &size); err != nil {
		return nil, fmt.Errorf("核心启动参数不可读取")
	}
	type unicodeString struct {
		Length, Maximum uint16
		Buffer          *uint16
	}
	value := (*unicodeString)(unsafe.Pointer(&data[0]))
	start := uintptr(unsafe.Pointer(&data[0]))
	ptr := uintptr(unsafe.Pointer(value.Buffer))
	if value.Length%2 != 0 || ptr < start || ptr+uintptr(value.Length) > start+uintptr(len(data)) {
		return nil, fmt.Errorf("核心启动参数缓冲区无效")
	}
	command := windows.UTF16ToString(unsafe.Slice(value.Buffer, int(value.Length)/2))
	runtime.KeepAlive(data)
	return windows.DecomposeCommandLine(command)
}
func processConfigPaths(process clashProcess) []string {
	o := meshclash.Startup(process.Args)
	var paths []string
	// Relative paths without a known -d cannot be resolved against XT's cwd.
	if o.File != "" {
		path := o.File
		if !filepath.IsAbs(path) && filepath.IsAbs(o.Directory) {
			path = filepath.Join(o.Directory, path)
		}
		if filepath.IsAbs(path) && !strings.HasPrefix(path, `\\`) {
			paths = append(paths, filepath.Clean(path))
		}
	}
	if filepath.IsAbs(o.Directory) && !strings.HasPrefix(o.Directory, `\\`) {
		for _, file := range []string{"clash-verge.yaml", "config.yaml"} {
			paths = append(paths, filepath.Join(o.Directory, file))
		}
	}
	paths = append(paths, clashConfigPaths()...)
	seen := map[string]bool{}
	var unique []string
	for _, path := range paths {
		key := strings.ToLower(filepath.Clean(path))
		if !seen[key] {
			unique = append(unique, path)
			seen[key] = true
		}
	}
	return unique
}
func clashPipeNames() []string {
	var result []string
	var entry windows.Win32finddata
	pattern, _ := windows.UTF16PtrFromString(`\\.\pipe\*`)
	h, err := windows.FindFirstFile(pattern, &entry)
	if err != nil {
		return nil
	}
	defer windows.FindClose(h)
	for i := 0; i < 8192; i++ {
		name := `\\.\pipe\` + windows.UTF16ToString(entry.FileName[:])
		if meshclash.ValidPipe(name) {
			result = append(result, name)
			if len(result) >= 32 {
				break
			}
		}
		if windows.FindNextFile(h, &entry) != nil {
			break
		}
	}
	return result
}

// tcpListeners selects only sockets owned by the observed running core. This is
// not a port scan; unrelated local HTTP services never receive Clash secrets.
func tcpListeners(pid uint32) (map[int]bool, error) {
	result := map[int]bool{}
	proc := windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	for _, family := range []uint32{windows.AF_INET, windows.AF_INET6} {
		size := uint32(0)
		code, _, _ := proc.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(family), 3, 0)
		if code != 0 && code != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			if family == windows.AF_INET6 {
				continue
			}
			return nil, fmt.Errorf("无法读取 Clash 监听端口（%d）", code)
		}
		if size < 4 {
			continue
		}
		if size > 16<<20 {
			return nil, fmt.Errorf("本机监听端口表异常")
		}
		data := make([]byte, size)
		code, _, _ = proc.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), 3, 0)
		if code != 0 {
			if family == windows.AF_INET6 {
				continue
			}
			return nil, fmt.Errorf("无法读取 Clash 监听端口（%d）", code)
		}
		rowSize, pidOffset, portOffset := 24, 20, 8
		if family == windows.AF_INET6 {
			rowSize, pidOffset, portOffset = 56, 52, 20
		}
		count := int(binary.LittleEndian.Uint32(data[:4]))
		if count > (len(data)-4)/rowSize {
			return nil, fmt.Errorf("监听端口表长度无效")
		}
		for i := 0; i < count; i++ {
			row := data[4+i*rowSize : 4+(i+1)*rowSize]
			if binary.LittleEndian.Uint32(row[pidOffset:]) == pid {
				port := int(binary.BigEndian.Uint16(row[portOffset:]))
				if port > 0 {
					result[port] = true
				}
			}
		}
	}
	return result, nil
}
func clashControlClient(endpoint meshclash.Endpoint, pid uint32) *meshclash.Client {
	t := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	base := "http://" + endpoint.Address
	if endpoint.Pipe != "" {
		base = "http://127.0.0.1"
		t.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := winio.DialPipeContext(ctx, endpoint.Pipe)
			if err != nil {
				reason := "管道连接失败"
				if errors.Is(err, os.ErrNotExist) {
					reason = "管道不存在"
				} else if errors.Is(err, os.ErrPermission) {
					reason = "管道访问权限不足"
				} else if errors.Is(err, context.DeadlineExceeded) {
					reason = "管道连接超时"
				}
				return nil, &meshclash.ControlTransportError{Reason: reason}
			}
			file, ok := conn.(interface{ Fd() uintptr })
			if !ok {
				conn.Close()
				return nil, &meshclash.ControlTransportError{Reason: "无法核对管道服务进程"}
			}
			var owner uint32
			if err = windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &owner); err != nil || owner != pid {
				conn.Close()
				return nil, &meshclash.ControlTransportError{Reason: "管道不属于当前 Clash 内核"}
			}
			return conn, nil
		}
	} else {
		t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			var port int
			host, rawPort, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if _, err = fmt.Sscan(rawPort, &port); err != nil {
				return nil, err
			}
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() {
				return nil, fmt.Errorf("管理接口不是本机回环地址")
			}
			ports, err := tcpListeners(pid)
			if err != nil || !ports[port] {
				return nil, &meshclash.ControlTransportError{Reason: "管理端口不属于当前 Clash 内核"}
			}
			return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, address)
		}
	}
	return &meshclash.Client{HTTP: &http.Client{Transport: t, Timeout: 1500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, URL: base, Secret: endpoint.Secret}
}
func discoverClashDetailed(process clashProcess, j meshclash.Journal) (*localClash, []clashAttempt, error) {
	paths := processConfigPaths(process)
	var attempts []clashAttempt
	var endpoints []struct {
		endpoint meshclash.Endpoint
		source   string
	}
	overrides := meshclash.Startup(process.Args)
	add := func(e meshclash.Endpoint, source string) {
		validated, err := meshclash.ValidateEndpoints(e)
		if err != nil {
			return
		}
		for _, item := range validated {
			endpoints = append(endpoints, struct {
				endpoint meshclash.Endpoint
				source   string
			}{item, source})
		}
	}
	// Prefer a journal's path only when it is still bound to the observed core.
	if j.Version != 0 {
		for i, path := range paths {
			if strings.EqualFold(path, j.ConfigPath) {
				paths = append([]string{path}, append(paths[:i], paths[i+1:]...)...)
				break
			}
		}
	}
	secret := ""
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			attempts = append(attempts, clashAttempt{Source: path, Result: "配置不存在或不可读取"})
			continue
		}
		parsed, err := meshclash.ReadControl(raw)
		if err != nil {
			attempts = append(attempts, clashAttempt{Source: path, Result: err.Error()})
			continue
		}
		secret = parsed.Secret
		for _, e := range []meshclash.Endpoint{parsed} {
			if overrides.HasSecret {
				e.Secret = overrides.Secret
			}
			if overrides.HasPipe {
				e.Pipe = overrides.Pipe
			}
			if overrides.HasAddress {
				e.Address = overrides.Address
			}
			add(e, path)
		}
	}
	if overrides.HasSecret {
		secret = overrides.Secret
	}
	add(meshclash.Endpoint{Address: overrides.Address, Pipe: overrides.Pipe, Secret: secret}, "@process")
	for _, pipe := range append(clashPipeNames(), `\\.\pipe\verge-mihomo`, `\\.\pipe\clash-verge`) {
		add(meshclash.Endpoint{Pipe: pipe, Secret: secret}, "@observed-pipe")
	}
	if ports, err := tcpListeners(process.PID); err == nil {
		count := 0
		for port := range ports {
			add(meshclash.Endpoint{Address: fmt.Sprintf("127.0.0.1:%d", port), Secret: secret}, "@observed-listener")
			count++
			if count >= 16 {
				break
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	seen := map[string]bool{}
	for _, candidate := range endpoints {
		e := candidate.endpoint
		key := e.Pipe + e.Address + "\x00" + e.Secret
		if seen[key] {
			continue
		}
		seen[key] = true
		if ctx.Err() != nil {
			attempts = append(attempts, clashAttempt{Result: "本轮接口发现超时，下轮继续"})
			break
		}
		client := clashControlClient(e, process.PID)
		cfg, err := client.Config(ctx)
		kind, target := "tcp", e.Address
		if e.Pipe != "" {
			kind, target = "pipe", e.Pipe
		}
		result := "已连接"
		if err != nil {
			result = err.Error()
			client.HTTP.CloseIdleConnections()
		}
		attempts = append(attempts, clashAttempt{Source: candidate.source, Transport: kind, Target: target, Result: result})
		if err == nil {
			return &localClash{client: client, config: cfg, path: candidate.source, corePath: process.Path}, attempts, nil
		}
	}
	return nil, attempts, fmt.Errorf("Clash 本机控制接口暂不可用，已记录配置/管道/端口的探测结果")
}

// observeClashOwner reads only current routes/proxy settings. It supplies enough
// information to yield without a controller, but never permits guessing a TUN
// stop operation or declaring an unmanaged connection protected by XT DNS.
func observeClashOwner(process clashProcess) (*localClash, error) {
	c := &localClash{corePath: process.Path, path: "@observed-owner"}
	disabled := false
	c.config.Tun.Enable = &disabled
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("无法确认其他虚拟网卡状态，保留现有保护")
	}
	for _, iface := range interfaces {
		n := strings.ToLower(iface.Name)
		if iface.Flags&net.FlagUp != 0 && (n == "mihomo" || n == "meta" || n == "clash" || strings.HasPrefix(n, "mihomo ")) {
			enabled := true
			c.config.Tun.Enable = &enabled
			c.config.Tun.Device = iface.Name
			break
		}
	}
	proxy, err := readSystemProxy()
	if err != nil {
		return nil, err
	}
	if proxy.Enabled {
		entries := strings.Split(proxy.Server, ";")
		ports, portErr := tcpListeners(process.PID)
		for _, entry := range entries {
			_, entry, hasProtocol := strings.Cut(entry, "=")
			if !hasProtocol {
				entry = proxy.Server
			}
			host, rawPort, e := net.SplitHostPort(strings.TrimSpace(entry))
			if e != nil {
				continue
			}
			ip := net.ParseIP(host)
			if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				continue
			}
			var port int
			if _, e = fmt.Sscan(rawPort, &port); e == nil && port > 0 && port <= 65535 {
				if portErr != nil {
					return nil, fmt.Errorf("无法核对本机代理端口归属，XT 未抢占")
				}
				if ports[port] {
					c.config.MixedPort = port
					break
				}
			}
		}
	}
	return c, nil
}
