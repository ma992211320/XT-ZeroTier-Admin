// Package boxrelay transports authorized IPv4 unicast between XTBox members
// of one ZeroTier network. It never opens sockets or installs system routes.
package boxrelay

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"time"
)

const (
	Port        = 41537
	headerSize  = 16 // message type, source, destination, selected transit (5 bytes each)
	maxPacket   = 9000
	MaxDatagram = maxPacket + 256
	probe       = 1
	reply       = 2
	data        = 3
)

type Member struct {
	ID        string
	IP        netip.Addr
	PublicKey []byte // X25519, pinned by the network membership authority
}

type nodeID [5]byte
type ticket [16]byte
type edge struct {
	kind          byte
	src, dst, via nodeID
}

func readID(s string) (nodeID, error) {
	var id nodeID
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(id) {
		return id, errors.New("invalid ZeroTier member ID")
	}
	copy(id[:], b)
	if id == (nodeID{}) || id[0] == 0xff {
		return id, errors.New("reserved member ID")
	}
	return id, nil
}

func (e edge) bytes() []byte {
	b := make([]byte, headerSize)
	b[0] = e.kind
	copy(b[1:6], e.src[:])
	copy(b[6:11], e.dst[:])
	copy(b[11:16], e.via[:])
	return b
}

func parseEdge(b []byte) edge {
	return edge{b[0], nodeID(b[1:6]), nodeID(b[6:11]), nodeID(b[11:16])}
}

func newTicket() ticket {
	var t ticket
	rand.Read(t[:])
	return t
}

type pairKeys struct{ hopOut, hopIn, endOut, endIn cipher.AEAD }

// The context includes the authoritative network, direction, layer and both
// identities. A member has keys for its own pairs only. Random GCM nonces
// are generated independently for each use, including after process restarts.
func derive(private *ecdh.PrivateKey, network string, self, other nodeID, public []byte) (pairKeys, error) {
	pk, err := ecdh.X25519().NewPublicKey(public)
	if err != nil {
		return pairKeys{}, err
	}
	shared, err := private.ECDH(pk)
	if err != nil {
		return pairKeys{}, err
	}
	key := func(label string, src, dst nodeID) cipher.AEAD {
		h := hmac.New(sha256.New, shared)
		h.Write([]byte("XTBox relay v1/" + network + "/" + label + "/"))
		h.Write(src[:])
		h.Write(dst[:])
		block, err := aes.NewCipher(h.Sum(nil))
		if err != nil {
			panic(err)
		}
		a, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			panic(err)
		}
		return a
	}
	return pairKeys{key("hop", self, other), key("hop", other, self), key("end", self, other), key("end", other, self)}, nil
}

type replayWindow struct {
	high uint64
	bits uint64
}

func (w *replayWindow) accept(seq uint64) bool {
	if seq == 0 {
		return false
	}
	if seq > w.high {
		w.bits = (w.bits << (seq - w.high)) | 1
		w.high = seq
		return true
	}
	delta := w.high - seq
	if delta >= 64 || w.bits&(uint64(1)<<delta) != 0 {
		return false
	}
	w.bits |= uint64(1) << delta
	return true
}

type epochWindow struct {
	epoch ticket
	at    time.Time
	replayWindow
}
type replayGuard struct{ slots [4]epochWindow }

const packetAge = 90 * time.Second

func (g *replayGuard) accept(epoch ticket, seq uint64, now time.Time) bool {
	free := -1
	for i := range g.slots {
		s := &g.slots[i]
		if s.epoch == epoch && !s.at.IsZero() {
			if !s.accept(seq) {
				return false
			}
			s.at = now
			return true
		}
		// A captured envelope is definitely outside its allowed clock window
		// before its nonce history is reclaimed, even if the sender clock leads.
		if s.at.IsZero() || now.Sub(s.at) > 2*packetAge+time.Second {
			free = i
		}
	}
	if free < 0 || seq == 0 {
		return false
	}
	g.slots[free] = epochWindow{epoch, now, replayWindow{seq, 1}}
	return true
}

// A transit can neither decrypt nor change the inner data. Its replayed
// ciphertext is independently rejected by the final member.
func seal(a cipher.AEAD, h edge, epoch ticket, seq uint64, now time.Time, content []byte) []byte {
	p := make([]byte, 32, len(content)+32)
	copy(p, epoch[:])
	binary.BigEndian.PutUint64(p[16:], seq)
	binary.BigEndian.PutUint64(p[24:], uint64(now.Unix()))
	p = append(p, content...)
	return a.Seal(nil, nil, p, h.bytes())
}

func open(a cipher.AEAD, h edge, g *replayGuard, now time.Time, b []byte) ([]byte, bool) {
	if len(b) < 32+a.Overhead() {
		return nil, false
	}
	p, err := a.Open(nil, nil, b, h.bytes())
	if err != nil {
		return nil, false
	}
	ts := int64(binary.BigEndian.Uint64(p[24:32]))
	if ts < now.Add(-packetAge).Unix() || ts > now.Add(packetAge).Unix() {
		return nil, false
	}
	if !g.accept(ticket(p[:16]), binary.BigEndian.Uint64(p[16:24]), now) {
		return nil, false
	}
	return p[32:], true
}

func packetAddresses(p []byte) (netip.Addr, netip.Addr, bool) {
	if len(p) < 20 || len(p) > maxPacket || p[0] != 0x45 || int(binary.BigEndian.Uint16(p[2:4])) != len(p) || p[8] == 0 || binary.BigEndian.Uint16(p[6:8])&0xbfff != 0 {
		return netip.Addr{}, netip.Addr{}, false
	}
	src, dst := netip.AddrFrom4([4]byte(p[12:16])), netip.AddrFrom4([4]byte(p[16:20]))
	switch p[9] {
	case 6:
		if len(p) < 40 || int(p[32]>>4)*4 < 20 || 20+int(p[32]>>4)*4 > len(p) {
			return src, dst, false
		}
	case 17:
		if len(p) < 28 || int(binary.BigEndian.Uint16(p[24:26])) != len(p)-20 || binary.BigEndian.Uint16(p[20:22]) == Port || binary.BigEndian.Uint16(p[22:24]) == Port {
			return src, dst, false
		}
	case 1:
		if len(p) < 28 || !slices.Contains([]byte{0, 8}, p[20]) || p[21] != 0 {
			return src, dst, false
		}
	default:
		return src, dst, false
	}
	return src, dst, src.IsGlobalUnicast() && dst.IsGlobalUnicast() && src != dst
}
