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

// ProbeTimeout includes the bundled core's five-second upstream request budget.
const ProbeTimeout = 6 * time.Second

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
	// Give both transports the full upstream budget within one probe deadline.
	deadline := time.Now().Add(timeout)
	udp := make(chan error, 1)
	go func() { udp <- probeTransport("udp4", address, deadline, message, query) }()
	tcpErr := probeTransport("tcp4", address, deadline, message, query)
	if err := <-udp; err != nil {
		return err
	}
	return tcpErr
}

func probeTransport(protocol, address string, deadline time.Time, message dnsmessage.Message, query []byte) error {
	dialer := net.Dialer{Deadline: deadline}
	conn, err := dialer.Dial(protocol, address)
	if err != nil {
		return fmt.Errorf("本地 DNS %s 未就绪：%w", protocol, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("设置本地 DNS %s 查询期限失败：%w", protocol, err)
	}
	var reply []byte
	if protocol == "udp4" {
		_, err = conn.Write(query)
		if err == nil {
			buf := make([]byte, 65535)
			var n int
			n, err = conn.Read(buf)
			reply = buf[:n]
		}
	} else {
		frame := make([]byte, 2+len(query))
		binary.BigEndian.PutUint16(frame, uint16(len(query)))
		copy(frame[2:], query)
		_, err = conn.Write(frame)
		if err == nil {
			var length [2]byte
			_, err = io.ReadFull(conn, length[:])
			if err == nil {
				reply = make([]byte, binary.BigEndian.Uint16(length[:]))
				_, err = io.ReadFull(conn, reply)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("本地 DNS %s 查询失败：%w", protocol, err)
	}
	var result dnsmessage.Message
	if err := result.Unpack(reply); err != nil {
		return fmt.Errorf("无效的本地 DNS %s 响应：%w", protocol, err)
	}
	if !result.Response || result.ID != message.ID || len(result.Questions) != 1 || result.Questions[0] != message.Questions[0] || result.RCode != dnsmessage.RCodeNameError {
		return fmt.Errorf("本地 DNS %s 未返回预期的上游 NXDOMAIN 响应", protocol)
	}
	return nil
}
