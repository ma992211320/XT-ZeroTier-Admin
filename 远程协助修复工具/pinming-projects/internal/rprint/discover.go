package rprint

import (
	"encoding/binary"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"pinming-projects/internal/winsys"
)

// FoundHost 搜索到的一台共享端。
type FoundHost struct {
	Addr string    `json:"addr"` // 搜到它的地址
	Info *HostInfo `json:"info"`
}

// scanHosts 一个网段最多扫这么多地址（/22）。更大的网段只扫本机所在的 /24。
const scanMaxHosts = 1022

// LocalAddrs 本机对外地址：ZeroTier 在前，局域网在后。共享端把它告诉使用端，
// 使用端在办公室走局域网、在外面走 ZeroTier。
func LocalAddrs() []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range [][]winsys.ZTAddr{winsys.ZeroTierAddrs(), winsys.LANAddrs()} {
		for _, a := range list {
			s := a.IP.String()
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// scanTargets 要扫的地址：ZeroTier 和局域网所在网段，跳过本机。
func scanTargets() []string {
	self := map[string]bool{}
	var nets []*net.IPNet
	for _, list := range [][]winsys.ZTAddr{winsys.ZeroTierAddrs(), winsys.LANAddrs()} {
		for _, a := range list {
			self[a.IP.String()] = true
			_, n, err := net.ParseCIDR(a.CIDR)
			if err != nil {
				continue
			}
			if ones, bits := n.Mask.Size(); bits-ones > 10 {
				n = &net.IPNet{IP: a.IP.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}
			}
			nets = append(nets, n)
		}
	}
	return hostsIn(nets, self)
}

func hostsIn(nets []*net.IPNet, skip map[string]bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range nets {
		ip4 := n.IP.To4()
		if ip4 == nil {
			continue
		}
		ones, bits := n.Mask.Size()
		size := uint32(1) << uint(bits-ones)
		if size < 4 || size-2 > scanMaxHosts {
			continue
		}
		base := binary.BigEndian.Uint32(ip4)
		for i := uint32(1); i < size-1; i++ {
			b := make(net.IP, 4)
			binary.BigEndian.PutUint32(b, base+i)
			s := b.String()
			if skip[s] || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Scan 在 ZeroTier 和局域网里找开着共享的电脑。extra 是手动输入的地址，一起查。
// key 用于有口令的共享端；口令不对的照样列出来，只是没有打印机列表。
func Scan(port int, key string, extra []string) []FoundHost {
	targets := append(append([]string{}, extra...), scanTargets()...)
	var (
		mu    sync.Mutex
		found []FoundHost
		names = map[string]bool{}
		wg    sync.WaitGroup
		sem   = make(chan struct{}, 128)
	)
	for _, ip := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string) {
			defer wg.Done()
			defer func() { <-sem }()
			c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(port)), 800*time.Millisecond)
			if err != nil {
				return
			}
			_ = c.Close()
			info, err := FetchInfo(ip, port, key, 15*time.Second)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			// 同一台电脑 ZeroTier、局域网各搜到一次，只留一条
			if names[info.Name] {
				return
			}
			names[info.Name] = true
			found = append(found, FoundHost{Addr: ip, Info: info})
		}(ip)
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].Info.Name < found[j].Info.Name })
	return found
}
