package main

import (
	"encoding/binary"
	"net/netip"
)

// Parse the x64 Windows IP_PKTINFO control message received on the relay socket.
func matchesInterface(oob []byte, ip netip.Addr, index int) bool {
	// WSACMSGHDR on x64 is {size_t len; int level, type}; IN_PKTINFO is 8 bytes.
	for len(oob) >= 16 {
		size := binary.LittleEndian.Uint64(oob)
		if size < 16 || size > uint64(len(oob)) {
			return false
		}
		if size == 24 && binary.LittleEndian.Uint32(oob[8:12]) == 0 && binary.LittleEndian.Uint32(oob[12:16]) == 19 {
			return netip.AddrFrom4([4]byte(oob[16:20])) == ip && int(binary.LittleEndian.Uint32(oob[20:24])) == index
		}
		padded := (size + 7) &^ 7
		if padded > uint64(len(oob)) {
			return false
		}
		oob = oob[padded:]
	}
	return false
}
