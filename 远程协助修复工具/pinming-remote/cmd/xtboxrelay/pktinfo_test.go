package main

import (
	"encoding/binary"
	"net/netip"
	"testing"
)

func TestPacketInfoRequiresAssignedInterfaceAndAddress(t *testing.T) {
	ip := netip.MustParseAddr("10.8.1.3")
	msg := make([]byte, 24)
	binary.LittleEndian.PutUint64(msg, 24)
	binary.LittleEndian.PutUint32(msg[12:], 19)
	copy(msg[16:], ip.AsSlice())
	binary.LittleEndian.PutUint32(msg[20:], 17)
	if !matchesInterface(msg, ip, 17) || matchesInterface(msg, ip, 6) || matchesInterface(msg, ip.Next(), 17) {
		t.Fatal("interface identity")
	}
	for i := 0; i < len(msg); i++ {
		if matchesInterface(msg[:i], ip, 17) {
			t.Fatal(i)
		}
	}
	other := make([]byte, 16)
	binary.LittleEndian.PutUint64(other, 16)
	if !matchesInterface(append(other, msg...), ip, 17) {
		t.Fatal("preceding control data")
	}
	binary.LittleEndian.PutUint64(msg, 1<<63)
	if matchesInterface(msg, ip, 17) {
		t.Fatal("malformed size")
	}
}
