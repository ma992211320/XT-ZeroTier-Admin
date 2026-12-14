package meshdns

import (
	"encoding/binary"
	"golang.org/x/net/dns/dnsmessage"
	"io"
	"net"
	"testing"
	"time"
)

func resolver(t *testing.T, rcode dnsmessage.RCode, withTCP bool) string {
	t.Helper()
	udp, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { udp.Close() })
	answer := func(query []byte) []byte {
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
	if withTCP {
		tcp, e := net.Listen("tcp4", udp.LocalAddr().String())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { tcp.Close() })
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
	if e := Probe(resolver(t, dnsmessage.RCodeNameError, true), time.Second); e != nil {
		t.Fatal(e)
	}
}
func TestProbeRejectsUDPOnlyAndFailedUpstream(t *testing.T) {
	for _, a := range []string{resolver(t, dnsmessage.RCodeNameError, false), resolver(t, dnsmessage.RCodeServerFailure, true), resolver(t, dnsmessage.RCodeSuccess, true)} {
		if e := Probe(a, 200*time.Millisecond); e == nil {
			t.Fatal("accepted failed DNS", a)
		}
	}
}
func TestDetectsLocalDNSPortCollision(t *testing.T) {
	a := resolver(t, dnsmessage.RCodeNameError, true)
	if e := CheckAvailable(a); e == nil {
		t.Fatal("ignored existing local resolver")
	}
}
