package meshdns

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const ProbeName = "xt-dns-probe.invalid."

// CheckAvailable avoids claiming ownership when another local DNS service is
// already listening. Sockets are closed before launching the managed core.
func CheckAvailable(address string) error {
	tcp, err := net.Listen("tcp4", address)
	if err != nil {
		return fmt.Errorf("XT 本地 DNS TCP 端口被占用：%w", err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp4", address)
	if err != nil {
		return fmt.Errorf("XT 本地 DNS UDP 端口被占用：%w", err)
	}
	defer udp.Close()
	return nil
}

// Probe requires a real UDP and TCP DNS reply, not merely a live control API.
// .invalid is excluded from fake-IP so the test also exercises upstream DNS.
func Probe(address string, timeout time.Duration) error {
	var seed [12]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return err
	}
	id := binary.BigEndian.Uint16(seed[:])
	name := dnsmessage.MustNewName(hex.EncodeToString(seed[:]) + "." + ProbeName)
	question := dnsmessage.Question{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	message := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{question}}
	query, err := message.Pack()
	if err != nil {
		return err
	}
	for _, protocol := range []string{"udp4", "tcp4"} {
		conn, e := net.DialTimeout(protocol, address, timeout)
		if e != nil {
			return fmt.Errorf("本地 DNS %s 未就绪：%w", protocol, e)
		}
		conn.SetDeadline(time.Now().Add(timeout))
		var reply []byte
		if protocol == "udp4" {
			_, e = conn.Write(query)
			if e == nil {
				buf := make([]byte, 65535)
				var n int
				n, e = conn.Read(buf)
				reply = buf[:n]
			}
		} else {
			frame := make([]byte, 2+len(query))
			binary.BigEndian.PutUint16(frame, uint16(len(query)))
			copy(frame[2:], query)
			_, e = conn.Write(frame)
			if e == nil {
				var length [2]byte
				_, e = io.ReadFull(conn, length[:])
				if e == nil {
					reply = make([]byte, binary.BigEndian.Uint16(length[:]))
					_, e = io.ReadFull(conn, reply)
				}
			}
		}
		conn.Close()
		if e != nil {
			return fmt.Errorf("本地 DNS %s 查询失败：%w", protocol, e)
		}
		var result dnsmessage.Message
		if e = result.Unpack(reply); e != nil {
			return fmt.Errorf("无效的本地 DNS 响应：%w", e)
		}
		if !result.Response || result.ID != id || len(result.Questions) != 1 || result.Questions[0] != question || result.RCode != dnsmessage.RCodeNameError {
			return fmt.Errorf("本地 DNS %s 未返回预期的上游 NXDOMAIN 响应", protocol)
		}
	}
	return nil
}
