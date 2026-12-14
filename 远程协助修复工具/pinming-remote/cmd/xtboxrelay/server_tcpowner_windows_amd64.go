package main

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
	"net/netip"
	"os"
	"unsafe"
)

// Query only when dialing or committing a failed flow. A closed/reused socket
// or a socket belonging to this service is never eligible.
var serverTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

func pendingTCPOwner(src, dst netip.AddrPort) uint32 {
	var size uint32
	for range 3 {
		var data []byte
		var ptr unsafe.Pointer
		if size != 0 {
			if size < 4 || size > 4<<20 {
				return 0
			}
			data = make([]byte, size)
			ptr = unsafe.Pointer(&data[0])
		}
		code, _, _ := serverTCPTable.Call(uintptr(ptr), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, 4, 0)
		if code == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if code != 0 || size < 4 || int(size) > len(data) {
			return 0
		}
		return pendingOwnerFromTable(data[:size], src, dst, uint32(os.Getpid()))
	}
	return 0
}
func pendingOwnerFromTable(table []byte, src, dst netip.AddrPort, self uint32) uint32 {
	if len(table) < 4 {
		return 0
	}
	n := binary.LittleEndian.Uint32(table)
	if uint64(n)*24 > uint64(len(table)-4) {
		return 0
	}
	for i := uint32(0); i < n; i++ {
		r := table[4+24*i:]
		if binary.LittleEndian.Uint32(r) != 3 || src.Addr() != netip.AddrFrom4([4]byte(r[4:8])) || src.Port() != binary.BigEndian.Uint16(r[8:10]) || dst.Addr() != netip.AddrFrom4([4]byte(r[12:16])) || dst.Port() != binary.BigEndian.Uint16(r[16:18]) {
			continue
		}
		pid := binary.LittleEndian.Uint32(r[20:24])
		if pid != self {
			return pid
		}
		return 0
	}
	return 0
}
