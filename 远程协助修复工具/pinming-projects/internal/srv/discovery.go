package srv

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/winsys"
)

// UDP 发现：用户端往 ZeroTier 网段广播一个固定口令，储存端应答自己的
// 地址和端口。这样用户端装完就能自动找到储存端，找不到才回落到手填 IP。
//
// 只对完全匹配口令的包应答，且应答内容不含任何敏感信息。

// startDiscovery 起 UDP 应答协程。
func (s *Server) startDiscovery(listenIP string, apiPort, discoveryPort int) error {
	// 绑 0.0.0.0 才能收到广播包（绑具体 IP 收不到目标为广播地址的包）
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: discoveryPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}
	s.udpConn = conn

	go func() {
		buf := make([]byte, 512)
		for {
			n, peer, err := conn.ReadFromUDP(buf)
			if err != nil {
				return // 连接关闭即退出
			}
			if strings.TrimSpace(string(buf[:n])) != proto.DiscoverMagic {
				continue
			}
			st := s.st.Settings()
			name := st.ServerName
			if name == "" {
				name = winsys.Hostname()
			}
			on := st.DriveOn()
			reply, _ := json.Marshal(proto.DiscoverReply{
				Magic:        proto.DiscoverMagic,
				ServerName:   name,
				Host:         s.replyHostFor(peer.IP, listenIP),
				APIPort:      apiPort,
				Version:      s.version,
				APIVersion:   proto.APIVersion,
				NetworkID:    st.NetworkID,
				DriveEnabled: &on,
				LANAddrs:     s.lanAddrs(),
				InstallID:    s.installID(), // 用户端按它认储存端，换 IP、走局域网都还是同一台
			})
			_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			_, _ = conn.WriteToUDP(reply, peer)
		}
	}()
	return nil
}

// replyHostFor 告诉对方该用哪个 IP 连本机。有 ZeroTier 就总报虚拟网地址：
// 用户端把它存成主地址，带着笔记本离开办公室也连得上；局域网地址另在 LANAddrs 里，
// 同一台储存端从虚拟网和局域网各收到一次广播也只算一台。
func (s *Server) replyHostFor(peer net.IP, fallback string) string {
	zt := winsys.ZeroTierAddrs()
	for _, a := range zt {
		if sameSubnet(a, peer) {
			return a.IP.String()
		}
	}
	if len(zt) > 0 {
		return zt[0].IP.String()
	}
	for _, a := range winsys.AllIPv4Addrs() {
		if sameSubnet(a, peer) {
			return a.IP.String()
		}
	}
	return fallback
}

func sameSubnet(a winsys.ZTAddr, peer net.IP) bool {
	_, ipnet, err := net.ParseCIDR(a.CIDR)
	if err != nil {
		return false
	}
	return ipnet.Contains(peer)
}

// Discover 用户端侧：广播探测储存端，等待 timeout 收集所有应答。
// 放在 srv 包是为了和应答逻辑贴在一起，改协议时不会漏改一边。
func Discover(discoveryPort int, timeout time.Duration) ([]proto.DiscoverReply, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// 往 ZeroTier 网段的定向广播地址发；没有 ZeroTier 网卡就退回全局广播
	targets := map[string]bool{}
	for _, a := range winsys.ZeroTierAddrs() {
		targets[a.Broadcast.String()] = true
	}
	if len(targets) == 0 {
		for _, a := range winsys.AllIPv4Addrs() {
			targets[a.Broadcast.String()] = true
		}
	}
	targets["255.255.255.255"] = true

	for t := range targets {
		dst := &net.UDPAddr{IP: net.ParseIP(t), Port: discoveryPort}
		if dst.IP == nil {
			continue
		}
		_, _ = conn.WriteToUDP([]byte(proto.DiscoverMagic), dst)
	}

	var out []proto.DiscoverReply
	seen := map[string]bool{}
	deadline := time.Now().Add(timeout)
	_ = conn.SetReadDeadline(deadline)
	buf := make([]byte, 2048)
	for time.Now().Before(deadline) {
		n, peer, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		var rep proto.DiscoverReply
		if json.Unmarshal(buf[:n], &rep) != nil || rep.Magic != proto.DiscoverMagic {
			continue
		}
		if rep.Host == "" {
			rep.Host = peer.IP.String()
		}
		key := fmt.Sprintf("%s:%d", rep.Host, rep.APIPort)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, rep)
	}
	return out, nil
}
