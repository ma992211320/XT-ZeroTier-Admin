package srv

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"pinming-projects/internal/proto"
)

func TestDiscoverRetriesMissedProbeAndCollectsUniqueReplies(t *testing.T) {
	server := listenDiscoveryTest(t)
	if err := server.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		replies []proto.DiscoverReply
		err     error
	}
	done := make(chan result, 1)
	go func() {
		replies, err := discoverUDP([]net.UDPAddr{*server.LocalAddr().(*net.UDPAddr)}, 600*time.Millisecond)
		done <- result{replies: replies, err: err}
	}()

	reply := func(peer *net.UDPAddr, response proto.DiscoverReply) {
		t.Helper()
		payload, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := server.WriteToUDP(payload, peer); err != nil {
			t.Fatal(err)
		}
	}
	first := proto.DiscoverReply{Magic: proto.DiscoverMagic, APIPort: 7820}
	second := proto.DiscoverReply{Magic: proto.DiscoverMagic, Host: "127.0.0.2", APIPort: 7820}
	buf := make([]byte, 128)
	for round := 1; round <= 3; round++ {
		n, peer, err := server.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("read discovery round %d: %v", round, err)
		}
		if string(buf[:n]) != proto.DiscoverMagic {
			t.Fatalf("round %d sent unexpected probe %q", round, buf[:n])
		}
		switch round {
		case 2:
			reply(peer, proto.DiscoverReply{Magic: proto.DiscoverMagic})
			reply(peer, first)
		case 3:
			reply(peer, first)
			reply(peer, second)
		}
	}
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if len(got.replies) != 2 || got.replies[0].Host != "127.0.0.1" || got.replies[1].Host != second.Host {
		t.Fatalf("want both valid endpoints once, got %+v", got.replies)
	}
}

func TestDiscoverNoReplyUsesSingleTimeout(t *testing.T) {
	server := listenDiscoveryTest(t)
	const timeout = 200 * time.Millisecond
	start := time.Now()
	replies, err := discoverUDP([]net.UDPAddr{*server.LocalAddr().(*net.UDPAddr)}, timeout)
	elapsed := time.Since(start)
	if err != nil || len(replies) != 0 {
		t.Fatalf("want no replies and no error, got %+v, %v", replies, err)
	}
	if elapsed < timeout || elapsed > timeout+250*time.Millisecond {
		t.Fatalf("discovery used %v with a total timeout of %v", elapsed, timeout)
	}
}

func listenDiscoveryTest(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}
