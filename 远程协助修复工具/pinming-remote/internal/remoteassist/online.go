package remoteassist

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"
)

// RegistrationOnline queries the rendezvous heartbeat, not session connectivity.
// An error means unknown; callers must never turn it into an offline result.
func RegistrationOnline(ctx context.Context, address, id string) (bool, error) {
	normalized, err := NormalizeID(id)
	if err != nil {
		return false, err
	}
	conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	return queryRegistration(ctx, conn, normalized)
}

func queryRegistration(ctx context.Context, conn net.Conn, normalized string) (bool, error) {
	deadline := time.Now().Add(3 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return false, err
	}
	// RendezvousMessage.online_request (23), OnlineRequest.peers (2).
	body := append([]byte{0xba, 0x01, byte(len(normalized) + 2), 0x12, byte(len(normalized))}, []byte(normalized)...)
	packet := append([]byte{byte(len(body) << 2)}, body...)
	if _, err := io.Copy(conn, bytes.NewReader(packet)); err != nil {
		return false, err
	}
	return readRegistrationReply(conn)
}

func readRegistrationReply(r io.Reader) (bool, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:1]); err != nil {
		return false, err
	}
	width := int(header[0]&3) + 1
	if _, err := io.ReadFull(r, header[1:width]); err != nil {
		return false, err
	}
	size := binary.LittleEndian.Uint32(header[:]) >> 2
	if size != 6 {
		return false, fmt.Errorf("unexpected registration response size: %d", size)
	}
	var body [6]byte
	if _, err := io.ReadFull(r, body[:]); err != nil {
		return false, err
	}
	// A single requested peer is represented by bit 7 in OnlineResponse.states.
	if body[0] != 0xc2 || body[1] != 1 || body[2] != 3 || body[3] != 0x0a || body[4] != 1 || body[5]&0x7f != 0 {
		return false, fmt.Errorf("invalid registration response")
	}
	return body[5]&0x80 != 0, nil
}
