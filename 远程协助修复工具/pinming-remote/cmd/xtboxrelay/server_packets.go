package main

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"time"
)

type serverFlowKey struct {
	local  uint16
	target netip.AddrPort
}
type observedSYN struct {
	seq         uint32
	first, last time.Time
	attempts    int
}

// Only retransmissions of the same unacknowledged, locally observed SYN
// establish a failure. Ordinary successful short connections do not add up.
func (o *observedSYN) failed(seq uint32, now time.Time) bool {
	if o.first.IsZero() || o.seq != seq || now.Sub(o.last) > 45*time.Second {
		*o = observedSYN{seq: seq, first: now, last: now, attempts: 1}
		return false
	}
	if now.Sub(o.last) >= 250*time.Millisecond {
		o.attempts++
		o.last = now
	}
	return o.attempts >= 2 && now.Sub(o.first) >= 250*time.Millisecond
}

type redirectSegment struct {
	src, dst netip.AddrPort
	seq      uint32
	flags    byte
	tcp      int
}

func parseRedirect(p []byte) (redirectSegment, bool) {
	if len(p) < 40 || p[0]>>4 != 4 || p[9] != 6 || int(binary.BigEndian.Uint16(p[2:4])) != len(p) || binary.BigEndian.Uint16(p[6:8])&0xbfff != 0 {
		return redirectSegment{}, false
	}
	off := int(p[0]&15) * 4
	if off < 20 || len(p) < off+20 {
		return redirectSegment{}, false
	}
	hdr := int(p[off+12]>>4) * 4
	if hdr < 20 || off+hdr > len(p) {
		return redirectSegment{}, false
	}
	src := netip.AddrPortFrom(netip.AddrFrom4([4]byte(p[12:16])), binary.BigEndian.Uint16(p[off:]))
	dst := netip.AddrPortFrom(netip.AddrFrom4([4]byte(p[16:20])), binary.BigEndian.Uint16(p[off+2:]))
	return redirectSegment{src, dst, binary.BigEndian.Uint32(p[off+4:]), p[off+13], off}, src.Port() != 0 && dst.Port() != 0
}

func (s redirectSegment) reflected(raw []byte, src, dst netip.AddrPort) []byte {
	p := append([]byte(nil), raw...)
	a, b := src.Addr().As4(), dst.Addr().As4()
	copy(p[12:16], a[:])
	copy(p[16:20], b[:])
	binary.BigEndian.PutUint16(p[s.tcp:], src.Port())
	binary.BigEndian.PutUint16(p[s.tcp+2:], dst.Port())
	return p
}

func prefixBounds(prefix netip.Prefix) (netip.Addr, netip.Addr) {
	first := prefix.Masked().Addr()
	b := first.As4()
	mask := ^uint32(0) >> prefix.Bits()
	binary.BigEndian.PutUint32(b[:], binary.BigEndian.Uint32(b[:])|mask)
	return first, netip.AddrFrom4(b)
}
func allowedServerTarget(local netip.Addr, target netip.AddrPort, fixed []netip.AddrPort, prefix netip.Prefix) bool {
	ip := target.Addr()
	if target.Port() == 0 || !ip.Is4() || !ip.IsGlobalUnicast() || ip == local {
		return false
	}
	if _, ok := slices.BinarySearchFunc(fixed, target, func(a, b netip.AddrPort) int { return a.Compare(b) }); ok {
		return true
	}
	if !prefix.IsValid() || !prefix.Addr().Is4() || prefix.Bits() == 0 || !prefix.Contains(local) || !prefix.Contains(ip) {
		return false
	}
	if prefix.Bits() >= 31 {
		return true
	}
	network, broadcast := prefixBounds(prefix)
	return ip != network && ip != broadcast
}
