package meshdns

import (
	"encoding/binary"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func resolverSockets(t *testing.T, withTCP bool) (net.PacketConn, net.Listener) {
	t.Helper()
	if !withTCP {
		udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return udp, nil
	}
	// TCP and UDP have separate port allocations and exclusions. Reserve a
	// usable TCP endpoint first and keep it open while acquiring the matching
	// UDP endpoint. A UDP collision only retries fixture setup, never Probe.
	const attempts = 16
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		tcp, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("reserve DNS fixture TCP endpoint: %v", err)
		}
		udp, err := net.ListenPacket("udp4", tcp.Addr().String())
		if err == nil {
			return udp, tcp
		}
		lastErr = err
		tcp.Close()
	}
	t.Fatalf("reserve DNS fixture TCP/UDP pair after %d attempts: %v", attempts, lastErr)
	return nil, nil
}

func resolver(t *testing.T, rcode dnsmessage.RCode, withTCP bool, beforeReply func()) string {
	t.Helper()
	udp, tcp := resolverSockets(t, withTCP)
	t.Cleanup(func() { udp.Close() })
	if tcp != nil {
		t.Cleanup(func() { tcp.Close() })
	}
	answer := func(query []byte) []byte {
		if beforeReply != nil {
			beforeReply()
		}
		var m dnsmessage.Message
		m.Unpack(query)
		m.Response = true
		m.RCode = rcode
		out, _ := m.Pack()
		return out
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, e := udp.ReadFrom(buf)
			if e != nil {
				return
			}
			udp.WriteTo(answer(buf[:n]), addr)
		}
	}()
	if tcp != nil {
		go func() {
			for {
				conn, e := tcp.Accept()
				if e != nil {
					return
				}
				go func() {
					defer conn.Close()
					var n [2]byte
					if _, e := io.ReadFull(conn, n[:]); e != nil {
						return
					}
					q := make([]byte, binary.BigEndian.Uint16(n[:]))
					if _, e := io.ReadFull(conn, q); e != nil {
						return
					}
					reply := answer(q)
					binary.BigEndian.PutUint16(n[:], uint16(len(reply)))
					conn.Write(append(n[:], reply...))
				}()
			}
		}()
	}
	return udp.LocalAddr().String()
}
func TestProbeRequiresUDPAndTCPUpstreamReplies(t *testing.T) {
	// Hold both replies until both requests arrive. A serial probe cannot pass.
	var arrived atomic.Int32
	ready, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(done) })
	addr := resolver(t, dnsmessage.RCodeNameError, true, func() {
		if arrived.Add(1) == 2 {
			close(ready)
		}
		select {
		case <-ready:
		case <-done:
		}
	})
	if e := Probe(addr, time.Second); e != nil {
		t.Fatal(e)
	}
}
func TestProbeRejectsUDPOnlyAndFailedUpstream(t *testing.T) {
	for _, a := range []string{resolver(t, dnsmessage.RCodeNameError, false, nil), resolver(t, dnsmessage.RCodeServerFailure, true, nil), resolver(t, dnsmessage.RCodeSuccess, true, nil)} {
		if e := Probe(a, 200*time.Millisecond); e == nil {
			t.Fatal("accepted failed DNS", a)
		}
	}
}
func TestDetectsLocalDNSPortCollision(t *testing.T) {
	a := resolver(t, dnsmessage.RCodeNameError, true, nil)
	if e := CheckAvailable(a); e == nil {
		t.Fatal("ignored existing local resolver")
	}
}
