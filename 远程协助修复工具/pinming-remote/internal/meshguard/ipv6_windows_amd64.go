package meshguard

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FWPM_SESSION0. A dynamic session ties these filters to the core's lifetime.
type wfpSession struct {
	Key            windows.GUID
	Display        display
	Flags          uint32
	TxnWaitTimeout uint32
	ProcessID      uint32
	SID            *windows.SID
	Username       *uint16
	KernelMode     int32
}

var (
	ipv6Subkey    = guid("{b225a36e-2ce5-4bd3-990b-26940ac89b77}")
	fieldProtocol = guid("{3971ef2b-623e-4f9a-8cb1-6e79b806b9a7}")
	fieldICMPType = guid("{0c1ba1af-5765-453f-af22-a8f791ac775b}")
	fieldRemoteIP = guid("{b235ae9a-1d64-49b8-a44c-5ff3d9095045}")
)

// StartIPv6Guard permits only verified ZeroTier transport and overlay traffic
// in addition to the existing core and neighbor discovery exceptions.
func StartIPv6Guard(zeroTierPath, corePath string, overlay ...OverlayRoute) (_ func(), err error) {
	if zeroTierPath == "" || corePath == "" || unsafe.Sizeof(wfpSession{}) != 72 {
		return nil, fmt.Errorf("无法建立 IPv6 保护会话")
	}
	zeroTier, err := applicationID(zeroTierPath)
	if err != nil {
		return nil, err
	}
	defer free.Call(uintptr(unsafe.Pointer(&zeroTier)))
	core, err := applicationID(corePath)
	if err != nil {
		return nil, err
	}
	defer free.Call(uintptr(unsafe.Pointer(&core)))

	name, _ := windows.UTF16PtrFromString("XT IPv6 出口保护")
	session := wfpSession{Display: display{Name: name}, Flags: 1 /* DYNAMIC */}
	var engine windows.Handle
	code, _, _ := engineOpen.Call(0, 10 /* RPC_C_AUTHN_WINNT */, 0, uintptr(unsafe.Pointer(&session)), uintptr(unsafe.Pointer(&engine)))
	if err := check("打开 IPv6 保护会话", code); err != nil {
		return nil, err
	}
	closeGuard := func() { engineClose.Call(uintptr(engine)) }
	defer func() {
		if err != nil {
			closeGuard()
		}
	}()
	code, _, _ = begin.Call(uintptr(engine), 0)
	if err := check("开始 IPv6 保护事务", code); err != nil {
		return nil, err
	}
	defer abort.Call(uintptr(engine))
	sub := sublayer{Key: ipv6Subkey, Display: display{Name: name}, Weight: 0xffff}
	code, _, _ = subAdd.Call(uintptr(engine), uintptr(unsafe.Pointer(&sub)), 0)
	if err := check("建立 IPv6 保护层", code); err != nil {
		return nil, err
	}

	// Allow the same neighbor discovery messages as strict-route. Router
	// solicitations are limited to the all-routers link-local multicast group.
	allRouters := [16]byte{0xff, 0x02, 15: 2}
	var pin runtime.Pinner
	pin.Pin(&allRouters)
	defer pin.Unpin()
	ndp := func(kind uint16) []condition {
		return []condition{
			{Key: fieldProtocol, Value: value{Type: 1 /* UINT8 */, Data: windows.IPPROTO_ICMPV6}},
			{Key: fieldICMPType, Value: value{Type: 2 /* UINT16 */, Data: uintptr(kind)}},
			{Key: fieldPort, Value: value{Type: 2 /* ICMP code */}},
		}
	}
	permits := [][]condition{
		{{Key: fieldApp, Value: value{Type: 12 /* BYTE_BLOB */, Data: uintptr(unsafe.Pointer(zeroTier))}},
			{Key: fieldProtocol, Value: value{Type: 1 /* UINT8 */, Data: windows.IPPROTO_UDP}}},
		{{Key: fieldApp, Value: value{Type: 12 /* BYTE_BLOB */, Data: uintptr(unsafe.Pointer(core))}}},
		append(ndp(133), condition{Key: fieldRemoteIP, Value: value{Type: 11 /* BYTE_ARRAY16 */, Data: uintptr(unsafe.Pointer(&allRouters))}}),
		ndp(135), ndp(136),
	}
	// Direct callers must observe the same conflict checks as the watcher.
	// In particular, a verified parent cannot permit a pending child subnet.
	trustedOverlay := TrustedOverlayRoutes(overlay)
	for i := range trustedOverlay {
		route := &trustedOverlay[i]
		if route.Prefix.Addr().Is6() {
			permits = append(permits, appendNetworkConditions(nil, route.Prefix, &route.LUID, &pin))
		}
	}
	for _, conditions := range permits {
		if err := addIPv6Filter(engine, name, 13, 0x1002 /* PERMIT */, conditions); err != nil {
			return nil, err
		}
	}
	// Local IPv6 IPC must remain available to ordinary applications. Excluding
	// loopback from this block leaves every other WFP sublayer in control.
	nonLoopback := []condition{{Key: fieldFlags, Match: 8, /* FLAGS_NONE_SET */
		Value: value{Type: 3 /* UINT32 */, Data: 1 /* IS_LOOPBACK */}}}
	if err := addIPv6Filter(engine, name, 12, 0x1001 /* BLOCK */, nonLoopback); err != nil {
		return nil, err
	}
	code, _, _ = commit.Call(uintptr(engine))
	runtime.KeepAlive(name)
	if err := check("提交 IPv6 保护规则", code); err != nil {
		return nil, err
	}
	return closeGuard, nil
}

func addIPv6Filter(engine windows.Handle, name *uint16, weight uintptr, actionType uint32, conditions []condition) error {
	f := filter{Display: display{Name: name}, Layer: layer6, SubLayer: ipv6Subkey,
		Weight: value{Type: 1 /* UINT8 */, Data: weight}, Count: uint32(len(conditions)),
		Conditions: unsafe.SliceData(conditions), Action: action{Type: actionType}}
	var id uint64
	code, _, _ := filterAdd.Call(uintptr(engine), uintptr(unsafe.Pointer(&f)), 0, uintptr(unsafe.Pointer(&id)))
	runtime.KeepAlive(conditions)
	return check("安装 IPv6 保护规则", code)
}
