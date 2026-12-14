package main

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"
)

func testSegment(src, dst netip.AddrPort, flags byte, seq uint32, payload []byte) []byte {
	p := make([]byte, 40+len(payload))
	p[0] = 0x45
	p[8] = 64
	p[9] = 6
	binary.BigEndian.PutUint16(p[2:], uint16(len(p)))
	a, b := src.Addr().As4(), dst.Addr().As4()
	copy(p[12:16], a[:])
	copy(p[16:20], b[:])
	binary.BigEndian.PutUint16(p[20:], src.Port())
	binary.BigEndian.PutUint16(p[22:], dst.Port())
	binary.BigEndian.PutUint32(p[24:], seq)
	p[32] = 5 << 4
	p[33] = flags
	copy(p[40:], payload)
	return p
}
func TestTransparentTCPReflectionsPreserveSequenceAndPayload(t *testing.T) {
	app := netip.MustParseAddrPort("192.168.42.21:53111")
	target := netip.MustParseAddrPort("192.168.42.138:9993")
	listener := netip.AddrPortFrom(app.Addr(), 50102)
	alias := netip.AddrPortFrom(target.Addr(), 41123)
	check := func(raw []byte, from, to netip.AddrPort) {
		before := bytes.Clone(raw)
		s, ok := parseRedirect(raw)
		if !ok {
			t.Fatal("invalid fixture")
		}
		reflected := s.reflected(raw, from, to)
		r, ok := parseRedirect(reflected)
		if !ok || r.src != from || r.dst != to || r.seq != s.seq || r.flags != s.flags || !bytes.Equal(reflected[24:], raw[24:]) || !bytes.Equal(raw, before) {
			t.Fatal("incorrect reflected packet")
		}
	}
	check(testSegment(app, target, 0x18, 932, []byte("fixture")), alias, listener)
	check(testSegment(listener, alias, 0x11, 815, nil), target, app)
	raw := testSegment(app, target, 0x02, 23, nil)
	raw[6] = 0x20
	if _, ok := parseRedirect(raw); ok {
		t.Fatal("fragment accepted")
	}
}
func TestFallbackEvidenceNeedsSameUnansweredSYN(t *testing.T) {
	now := time.Unix(800, 0)
	var o observedSYN
	if o.failed(10, now) || o.failed(10, now.Add(time.Millisecond)) || o.failed(10, now.Add(100*time.Millisecond)) {
		t.Fatal("premature")
	}
	if !o.failed(10, now.Add(3*time.Second)) || !o.failed(10, now.Add(9*time.Second)) {
		t.Fatal("missed repeated native failure")
	}
	if o.failed(11, now.Add(14*time.Second)) || o.failed(11, now.Add(time.Minute)) {
		t.Fatal("carried evidence into unrelated SYN")
	}
}
