package meshdesk

// 解锁测试：走出口时，测试连接绑定到出口所在的 ZeroTier 网卡（IP_UNICAST_IF），
// 域名经同一网卡用 DoH（1.1.1.1 / 8.8.8.8）解析——本程序在智能分流规则里是直连的，
// 不绑定的话测到的是本机网络；系统 DNS 在分流时会返回虚拟网卡的假 IP，也不能用。
// 没走出口时直接用本机网络测。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"pinming-remote/internal/unlock"
)

// ipUnicastIf Windows 的 IP_UNICAST_IF：让这个套接字只从指定网卡发出。
const ipUnicastIf = 31

// UnlockResult 窗口显示：经哪里测的，以及各项结果。
type UnlockResult struct {
	Via   string        `json:"via"`
	Items []unlock.Item `json:"items"`
}

// UnlockNames 测试项（界面按这个顺序画卡片）。
func (a *App) UnlockNames() []string { return unlock.Names }

// UnlockTest 测 names（为空测全部）。
func (a *App) UnlockTest(names []string) UnlockResult {
	st := loadStatus()
	if !st.Active {
		return UnlockResult{Via: "当前直连，测的是本机网络", Items: unlock.Run(context.Background(), directClient(), names)}
	}
	idx := ifIndexFor(st.Gateway)
	if idx == 0 {
		return UnlockResult{Via: "找不到出口所在的 ZeroTier 网卡"}
	}
	client := exitClient(idx, st)
	defer client.CloseIdleConnections()
	return UnlockResult{Via: "经出口「" + st.Label + "」测试", Items: unlock.Run(context.Background(), client, names)}
}

// unlockText 解锁测试结果的文字版（网站后台「组网助手」远程解锁测试用）。
func unlockText() string {
	r := (&App{}).UnlockTest(nil)
	var b strings.Builder
	b.WriteString(r.Via + "\n")
	text := map[string]string{"yes": "支持", "no": "不支持", "original": "仅自制剧", "failed": "测试失败"}
	for _, it := range r.Items {
		fmt.Fprintf(&b, "  %-16s %-8s %-5s 延迟 %d ms %s\n", it.Name, text[it.Status], it.Region, it.LatencyMS, it.Detail)
	}
	return b.String()
}

func directClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

// boundDialer 只从第 idx 块网卡出去的 IPv4 连接。
func boundDialer(idx int) *net.Dialer {
	return &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			err := c.Control(func(fd uintptr) {
				// IPv4 下网卡编号按网络字节序传
				v := uint32(idx)
				v = v>>24 | v>>8&0xff00 | v<<8&0xff0000 | v<<24
				serr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIf, int(v))
			})
			if err != nil {
				return err
			}
			return serr
		},
	}
}

func exitClient(idx int, st routeStatus) *http.Client {
	dialer := boundDialer(idx)
	if st.RegionalDNSPort == 0 {
		return unlock.ExitClient(dialer)
	}
	address := st.RegionalDNSAddress
	if address == "" {
		address = st.Gateway
	}
	endpoint := net.JoinHostPort(address, strconv.Itoa(int(st.RegionalDNSPort)))
	return unlock.ExitClientWithDNS(dialer, endpoint)
}
