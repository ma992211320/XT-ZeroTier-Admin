//go:build windows

package lockhost

import (
	"context"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/gbk"
	"pinming-remote/internal/session"
)

// 实时在线：枚举锁服务的已建立 TCP 连接（客户端用锁必须和 4000/7800 保持
// 连接，断开即下线）。与官方监控面板同源，能拿到真实客户端局域网 IP。

var netstatRx = regexp.MustCompile(`^\s*TCP\s+(\S+):(\d+)\s+(\S+):(\d+)\s+ESTABLISHED\s+(\d+)\s*$`)

// lockProcessPIDs 返回 PMNetServer / PMNetService 的进程 PID 集合。
func lockProcessPIDs() map[string]bool {
	pids := map[string]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return pids
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return pids
	}
	for {
		name := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if name == "pmnetserver.exe" || name == "pmnetservice.exe" {
			pids[strconv.FormatUint(uint64(pe.ProcessID), 10)] = true
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return pids
}

// CollectLiveConnections 跑一次 netstat -ano -p TCP 并按远端 IP 聚合。
// 过滤规则与 PS 版一致：回环排除；本地端口 4000/7800 或属主进程为锁服务进程。
func CollectLiveConnections(resolveNames bool) session.LiveSnapshot {
	lockPids := lockProcessPIDs()
	lockPorts := map[string]bool{"4000": true, "7800": true}

	out, err := runHidden("netstat", "-ano", "-p", "TCP")
	if err != nil && len(out) == 0 {
		return session.LiveSnapshot{NetstatOk: false}
	}
	lines := strings.Split(gbk.Decode(out), "\n")

	type agg struct {
		conns int
		ports map[string]bool
	}
	byIP := map[string]*agg{}
	for _, ln := range lines {
		m := netstatRx.FindStringSubmatch(strings.TrimRight(ln, "\r"))
		if m == nil {
			continue
		}
		rip := m[3]
		if rip == "127.0.0.1" || rip == "[::1]" || rip == "::1" || rip == "0.0.0.0" {
			continue
		}
		lport, pid := m[2], m[5]
		if !lockPids[pid] && !lockPorts[lport] {
			continue
		}
		a, ok := byIP[rip]
		if !ok {
			a = &agg{ports: map[string]bool{}}
			byIP[rip] = a
		}
		a.conns++
		a.ports[lport] = true
	}

	snap := session.LiveSnapshot{NetstatOk: len(lines) > 0}
	resolved := 0
	for ip, a := range byIP {
		name := ""
		// 反查机器名：NetBIOS(700ms) -> DNS(800ms) -> 2小时内的旧成功结果。最多 16 个。
		if resolveNames && resolved < 16 {
			resolved++
			name = MachineNameCached(ip)
		}
		var ports []string
		for p := range a.ports {
			ports = append(ports, p)
		}
		snap.Clients = append(snap.Clients, session.LiveConn{
			IP: ip, Machine: name, Conns: a.conns, Ports: ports,
		})
	}
	return snap
}

// 缓存 10 秒：/lockinfo 的 JSON 输出和会话在线判定都要用，
// 避免一次请求跑两遍 netstat/NetBIOS。
var (
	liveMu      sync.Mutex
	liveCache   *session.LiveSnapshot
	liveCacheAt time.Time
)

func LiveConnectionsCached() session.LiveSnapshot {
	liveMu.Lock()
	defer liveMu.Unlock()
	if liveCache != nil && time.Since(liveCacheAt) < 10*time.Second {
		return *liveCache
	}
	s := CollectLiveConnections(true)
	liveCache = &s
	liveCacheAt = time.Now()
	return s
}

// ---------------------------------------------------------------------------
// NetBIOS 直查机器名（自发 NBSTAT 查询包到 UDP137，不依赖 DNS）。
// 单包 + 700ms 超时；名字是 OEM 编码（中文机器名按 GBK 解）。查不到返回空串。
// ---------------------------------------------------------------------------

func nbtName(ip string) string {
	conn, err := net.DialTimeout("udp", net.JoinHostPort(ip, "137"), 700*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(700 * time.Millisecond))

	q := make([]byte, 50)
	q[0], q[1] = 0xA2, 0x48 // 事务ID（任意）
	q[5] = 1                // QDCOUNT=1
	q[12] = 0x20            // 名字段长 32
	q[13], q[14] = 0x43, 0x4B // 'CK' = 通配名 '*' 的编码头
	for i := 15; i < 45; i++ {
		q[i] = 0x41 // 其余补 'A'
	}
	q[47] = 0x21 // 类型 NBSTAT
	q[49] = 0x01 // 类 IN
	if _, err := conn.Write(q); err != nil {
		return ""
	}
	r := make([]byte, 1024)
	n, err := conn.Read(r)
	if err != nil || n < 57 {
		return ""
	}
	num := int(r[56])
	pos := 57
	for i := 0; i < num; i++ {
		if pos+18 > n {
			break
		}
		suffix := r[pos+15]
		flags := int(r[pos+16])<<8 | int(r[pos+17])
		// 后缀 0x00 + UNIQUE（组标志位为0）= 计算机名
		if suffix == 0 && flags&0x8000 == 0 {
			nm := strings.TrimSpace(gbk.Decode(r[pos : pos+15]))
			if nm != "" {
				return strings.ToUpper(nm)
			}
		}
		pos += 18
	}
	return ""
}

func dnsName(ip string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	names, err := net.DefaultResolver.LookupAddr(ctx, ip)
	if err != nil || len(names) == 0 {
		return ""
	}
	host := strings.TrimSuffix(names[0], ".")
	if i := strings.Index(host, "."); i > 0 {
		host = host[:i]
	}
	return strings.ToUpper(host)
}

// IP -> 机器名，带粘性缓存：
//   成功结果缓存10分钟；失败结果60秒内不重试；
//   这次查失败但2小时内成功过 → 沿用旧名字（偶发丢包会让名单抖动）。
type nbtEntry struct {
	name string
	at   time.Time
}

var (
	nbtMu    sync.Mutex
	nbtCache = map[string]nbtEntry{}
)

func MachineNameCached(ip string) string {
	now := time.Now()
	nbtMu.Lock()
	c, hasCache := nbtCache[ip]
	nbtMu.Unlock()
	if hasCache {
		age := now.Sub(c.at)
		if c.name != "" && age < 10*time.Minute {
			return c.name
		}
		if c.name == "" && age < time.Minute {
			return ""
		}
	}
	n := nbtName(ip)
	if n == "" {
		n = dnsName(ip)
	}
	nbtMu.Lock()
	defer nbtMu.Unlock()
	if n != "" {
		nbtCache[ip] = nbtEntry{name: n, at: now}
		return n
	}
	if hasCache && c.name != "" && now.Sub(c.at) < 2*time.Hour {
		return c.name // 沿用旧名字，不覆盖缓存
	}
	nbtCache[ip] = nbtEntry{name: "", at: now}
	return ""
}

// runHidden 执行外部命令且不闪黑窗（GUI 程序里调用 netstat 等）。
func runHidden(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Output()
}
