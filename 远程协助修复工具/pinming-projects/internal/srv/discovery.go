package srv

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"slices"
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
func (s *Server) startDiscovery(apiPort, discoveryPort int) error {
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
			host := discoveryHost(peer.IP, winsys.ZeroTierAddrs(), winsys.LANAddrs(), s.ListenAddrs())
			if host == "" {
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
				Host:         host,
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

// discoveryHost 优先返回请求方所在虚拟网内实际在监听的 IP。
func discoveryHost(peer net.IP, zt, lan []winsys.ZTAddr, listening []string) string {
	var sameNetwork, firstZT string
	bestPrefix, peerOnZT := -1, false
	for _, a := range zt {
		ip := a.IP.String()
		active := slices.Contains(listening, ip)
		if active && firstZT == "" {
			firstZT = ip
		}
		_, subnet, err := net.ParseCIDR(a.CIDR)
		if err != nil || !subnet.Contains(peer) {
			continue
		}
		peerOnZT = true
		if prefix, _ := subnet.Mask.Size(); active && prefix > bestPrefix {
			sameNetwork, bestPrefix = ip, prefix
		}
	}
	if peerOnZT {
		return sameNetwork // 该网段没有有效监听时，不用其他网段地址应答。
	}
	if firstZT != "" {
		return firstZT // 从办公网发现的用户端仍优先记下可跨网使用的地址。
	}
	for _, a := range lan {
		if _, subnet, err := net.ParseCIDR(a.CIDR); err == nil && subnet.Contains(peer) && slices.Contains(listening, a.IP.String()) {
			return a.IP.String()
		}
	}
	if peer.IsLoopback() && slices.Contains(listening, "127.0.0.1") {
		return "127.0.0.1"
	}
	return ""
}

// Discover 用户端侧：广播探测储存端，等待 timeout 收集所有应答。
// 放在 srv 包是为了和应答逻辑贴在一起，改协议时不会漏改一边。
func Discover(discoveryPort int, timeout time.Duration) ([]proto.DiscoverReply, error) {
	// 广播目标维持为 ZeroTier 网段和全局广播；无 ZeroTier 时补用本机 IPv4 网段。
	addrs := winsys.ZeroTierAddrs()
	if len(addrs) == 0 {
		addrs = winsys.AllIPv4Addrs()
	}
	targets := []net.UDPAddr{{IP: net.IPv4bcast, Port: discoveryPort}}
	seen := map[string]bool{net.IPv4bcast.String(): true}
	for _, a := range addrs {
		if ip := a.Broadcast.To4(); ip != nil && !seen[ip.String()] {
			seen[ip.String()] = true
			targets = append(targets, net.UDPAddr{IP: ip, Port: discoveryPort})
		}
	}
	return discoverUDP(targets, timeout)
}

func discoverUDP(targets []net.UDPAddr, timeout time.Duration) ([]proto.DiscoverReply, error) {
	if timeout <= 0 {
		return nil, nil
	}
	start := time.Now()
	deadline := start.Add(timeout)
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return nil, err
	}

	const rounds = 3
	request := []byte(proto.DiscoverMagic)
	type endpoint struct {
		host string
		port int
	}
	var out []proto.DiscoverReply
	seen := map[endpoint]bool{}
	buf := make([]byte, 2048)
	for round := 1; round <= rounds && time.Now().Before(deadline); round++ {
		for _, target := range targets {
			// 单个网段发送失败时，其余网段仍可应答。
			_, _ = conn.WriteToUDP(request, &target)
		}
		// 到下轮广播前持续收包，三个窗口共用同一个总时限。
		readUntil := deadline
		if round < rounds {
			readUntil = start.Add(timeout / rounds * time.Duration(round))
		}
		if err := conn.SetReadDeadline(readUntil); err != nil {
			return out, err
		}
		for time.Now().Before(readUntil) {
			n, peer, err := conn.ReadFromUDP(buf)
			if errors.Is(err, os.ErrDeadlineExceeded) {
				break
			}
			if err != nil {
				return out, err
			}
			var rep proto.DiscoverReply
			if json.Unmarshal(buf[:n], &rep) != nil || rep.Magic != proto.DiscoverMagic || rep.APIPort < 1 || rep.APIPort > 65535 {
				continue
			}
			if rep.Host == "" {
				rep.Host = peer.IP.String()
			}
			key := endpoint{host: rep.Host, port: rep.APIPort}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, rep)
		}
	}
	return out, nil
}
