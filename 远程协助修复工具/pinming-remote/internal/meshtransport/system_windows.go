package meshtransport

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ipHelper = windows.NewLazySystemDLL("iphlpapi.dll")
var initializeRoute = ipHelper.NewProc("InitializeIpForwardEntry")
var createRoute = ipHelper.NewProc("CreateIpForwardEntry2")
var deleteRoute = ipHelper.NewProc("DeleteIpForwardEntry2")
var bestRoute = ipHelper.NewProc("GetBestRoute2")

type nativeBackend struct{}

func newBackend() backend { return nativeBackend{} }

func nativeRoutes() ([]Route, error) {
	var t *windows.MibIpForwardTable2
	if e := windows.GetIpForwardTable2(windows.AF_INET, &t); e != nil {
		return nil, e
	}
	if t == nil {
		return nil, errors.New("Windows 路由表为空")
	}
	defer windows.FreeMibTable(unsafe.Pointer(t))
	if t.NumEntries > 100000 {
		return nil, errors.New("Windows 路由表大小异常")
	}
	var out []Route
	for _, r := range t.Rows() {
		if v, ok := readRoute(r); ok {
			out = append(out, v)
		}
	}
	return out, nil
}

func (nativeBackend) Snapshot() (networkSnapshot, error) {
	rows, e := nativeRoutes()
	if e != nil {
		return networkSnapshot{}, e
	}
	s := networkSnapshot{Routes: rows}
	size := uint32(15000)
	var storage []byte
	var head *windows.IpAdapterAddresses
	for i := 0; i < 5; i++ {
		if size == 0 || size > 16*1024*1024 {
			return s, errors.New("Windows 网卡缓冲区大小异常")
		}
		storage = make([]byte, size)
		head = (*windows.IpAdapterAddresses)(unsafe.Pointer(&storage[0]))
		e = windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_INCLUDE_ALL_INTERFACES, 0, head, &size)
		if e == nil {
			break
		}
		if !errors.Is(e, windows.ERROR_BUFFER_OVERFLOW) || i == 4 {
			return s, e
		}
	}
	defer runtime.KeepAlive(storage)
	for p := head; p != nil; p = p.Next {
		name := windows.UTF16PtrToString(p.FriendlyName)
		desc := windows.UTF16PtrToString(p.Description)
		row := windows.MibIfRow2{InterfaceLuid: p.Luid, InterfaceIndex: p.IfIndex}
		hardware := false
		if e := windows.GetIfEntry2Ex(0, &row); e == nil {
			hardware = row.InterfaceAndOperStatusFlags&1 != 0
		}
		physical := hardware && (p.IfType == windows.IF_TYPE_ETHERNET_CSMACD || p.IfType == windows.IF_TYPE_IEEE80211)
		for _, term := range []string{"zerotier", "xtmesh", "meta tunnel", "wintun", "wireguard", "tailscale", "tap-windows", "vmware", "virtual", "hyper-v"} {
			if strings.Contains(strings.ToLower(name+" "+desc), term) {
				physical = false
			}
		}
		s.Adapters = append(s.Adapters, adapter{p.IfIndex, p.Luid, name, p.Ipv4Metric, p.OperStatus == windows.IfOperStatusUp, physical})
	}
	return s, nil
}

func socketAddress(s string) (windows.RawSockaddrInet, error) {
	var out windows.RawSockaddrInet
	a, e := netip.ParseAddr(s)
	if e != nil || !a.Is4() {
		return out, fmt.Errorf("无效 IPv4 地址 %q", s)
	}
	p := (*windows.RawSockaddrInet4)(unsafe.Pointer(&out))
	p.Family = windows.AF_INET
	p.Addr = a.As4()
	return out, nil
}
func rowFor(r Route) (windows.MibIpForwardRow2, error) {
	var row windows.MibIpForwardRow2
	if !validOwned(r) {
		return row, errors.New("拒绝非本助手公网主机路由")
	}
	initializeRoute.Call(uintptr(unsafe.Pointer(&row)))
	p, _ := netip.ParsePrefix(r.Prefix)
	row.DestinationPrefix.Prefix, _ = socketAddress(p.Addr().String())
	row.DestinationPrefix.PrefixLength = 32
	row.NextHop, _ = socketAddress(r.Gateway)
	row.InterfaceIndex = r.InterfaceIndex
	row.InterfaceLuid = r.InterfaceLUID
	row.Metric = r.Metric
	row.Protocol = r.Protocol
	row.SitePrefixLength = 0
	row.ValidLifetime = ^uint32(0)
	row.PreferredLifetime = ^uint32(0)
	row.Publish = 0
	row.Immortal = 0
	return row, nil
}
func readRoute(r windows.MibIpForwardRow2) (Route, bool) {
	if r.DestinationPrefix.Prefix.Family != windows.AF_INET || r.NextHop.Family != windows.AF_INET || r.DestinationPrefix.PrefixLength > 32 {
		return Route{}, false
	}
	d := (*windows.RawSockaddrInet4)(unsafe.Pointer(&r.DestinationPrefix.Prefix)).Addr
	g := (*windows.RawSockaddrInet4)(unsafe.Pointer(&r.NextHop)).Addr
	return Route{netip.PrefixFrom(netip.AddrFrom4(d), int(r.DestinationPrefix.PrefixLength)).Masked().String(), netip.AddrFrom4(g).String(), r.InterfaceIndex, r.InterfaceLuid, r.Metric, r.Protocol}, true
}
func (nativeBackend) Add(r Route) error {
	row, e := rowFor(r)
	if e != nil {
		return e
	}
	code, _, _ := createRoute.Call(uintptr(unsafe.Pointer(&row)))
	if code == 183 || code == 5010 {
		return errAlreadyExists
	}
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
func (nativeBackend) DeleteExact(r Route) error {
	if !validOwned(r) {
		return errors.New("拒绝清理非本助手公网主机路由")
	}
	rows, e := nativeRoutes()
	if e != nil {
		return e
	}
	if !containsRoute(rows, r) {
		return nil
	} // altered/absent rows are not ours to remove
	row, e := rowFor(r)
	if e != nil {
		return e
	}
	code, _, _ := deleteRoute.Call(uintptr(unsafe.Pointer(&row)))
	if code == 1168 || code == 2 {
		return nil
	}
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
func (nativeBackend) Best(ip string) (Route, error) {
	dst, e := socketAddress(ip)
	if e != nil {
		return Route{}, e
	}
	var row windows.MibIpForwardRow2
	var src windows.RawSockaddrInet
	code, _, _ := bestRoute.Call(0, 0, 0, uintptr(unsafe.Pointer(&dst)), 0, uintptr(unsafe.Pointer(&row)), uintptr(unsafe.Pointer(&src)))
	if code != 0 {
		return Route{}, syscall.Errno(code)
	}
	r, ok := readRoute(row)
	if !ok {
		return Route{}, errors.New("Windows 最佳路由不是 IPv4")
	}
	return r, nil
}
func replaceFile(src, dst string) error {
	s, e := windows.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	d, e := windows.UTF16PtrFromString(dst)
	if e != nil {
		return e
	}
	return windows.MoveFileEx(s, d, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
