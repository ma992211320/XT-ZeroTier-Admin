// Package boxrelayclient authenticates an XTBox machine to the private
// network directory using its installed ZeroTier identity. Private identity
// bytes are never included in an HTTP request or in an error.
package boxrelayclient

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/sha512"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pinming-remote/internal/boxrelay"
)

var ErrDenied = errors.New("relay directory denied this membership")

const directoryBase = "https://zero.kj1001.top"

type Local struct {
	Network, Node string
	IP            netip.Addr
	IfIndex       int
}
type Entry struct {
	Member  boxrelay.Member
	Expires time.Time
}
type Roster struct {
	Token       string
	Expires     time.Time
	Members     []Entry
	ServerRelay bool
}

const maxLease = 90 * time.Second
const maxBody = 96 << 10

var httpDirectory = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{
	TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second,
}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func validHex(s string, n int) bool {
	if len(s) != n || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func post(ctx context.Context, hc *http.Client, base, path string, body any, out any) error {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid relay directory HTTPS origin")
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/box/relay/"+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	safeClient := *hc
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safeClient.Do(req)
	if err != nil {
		return fmt.Errorf("relay directory transport: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return ErrDenied
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("relay directory HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return errors.New("invalid directory response size")
	}
	var r struct {
		OK   bool            `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &r) != nil || !r.OK || json.Unmarshal(r.Data, out) != nil {
		return errors.New("invalid directory reply")
	}
	return nil
}

func signIdentity(identity []byte, node string, msg []byte) (string, error) {
	fields := bytes.Split(bytes.TrimSpace(identity), []byte(":"))
	if len(fields) != 4 || string(fields[0]) != node || string(fields[1]) != "0" || len(fields[2]) != 128 || len(fields[3]) != 128 {
		return "", errors.New("ZeroTier identity does not match local node")
	}
	var seed [32]byte
	if _, err := hex.Decode(seed[:], fields[3][64:]); err != nil {
		return "", errors.New("invalid ZeroTier signing key")
	}
	defer clear(seed[:])
	key := ed25519.NewKeyFromSeed(seed[:])
	defer clear(key)
	var pub [32]byte
	if _, err := hex.Decode(pub[:], fields[2][64:]); err != nil || !bytes.Equal(key[32:], pub[:]) {
		return "", errors.New("ZeroTier identity key mismatch")
	}
	digest := sha512.Sum512(msg)
	signature := ed25519.Sign(key, digest[:32])
	return hex.EncodeToString(append(signature, digest[:32]...)), nil
}

// PDO implementations may encode a database timestamp as a string.
type wireTime int64

func (w *wireTime) UnmarshalJSON(raw []byte) error {
	v := string(raw)
	if len(v) > 1 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return errors.New("invalid directory timestamp")
	}
	*w = wireTime(n)
	return nil
}

type response struct {
	ServerRelay bool     `json:"server_relay"`
	Token       string   `json:"token"`
	Expires     wireTime `json:"expires_at"`
	ServerTime  wireTime `json:"server_time"`
	Members     []struct {
		ID      string   `json:"node_id"`
		IP      string   `json:"ip"`
		Public  string   `json:"public_key"`
		Expires wireTime `json:"expires_at"`
	} `json:"members"`
}

func (r response) parse(local Local, public []byte, start time.Time) (Roster, error) {
	expiry := func(t wireTime) (time.Time, error) {
		d := int64(t - r.ServerTime)
		if r.ServerTime <= 0 || d <= 0 || d > int64(maxLease/time.Second) {
			return time.Time{}, errors.New("invalid directory lease")
		}
		return start.Add(time.Duration(d) * time.Second), nil
	}
	end, err := expiry(r.Expires)
	if err != nil || !validHex(r.Token, 64) || len(r.Members) > 256 || len(r.Members) == 0 {
		return Roster{}, errors.New("invalid relay directory lease")
	}
	out := Roster{ServerRelay: r.ServerRelay, Token: r.Token, Expires: end}
	ids := map[string]bool{}
	ips := map[netip.Addr]bool{}
	keys := map[string]bool{}
	self := false
	for _, v := range r.Members {
		expires, err := expiry(v.Expires)
		if err != nil {
			return Roster{}, err
		}
		ip, err := netip.ParseAddr(v.IP)
		if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || !validHex(v.ID, 10) || v.ID == "0000000000" || strings.HasPrefix(v.ID, "ff") || !validHex(v.Public, 64) || ids[v.ID] || ips[ip] || keys[v.Public] {
			return Roster{}, errors.New("ambiguous relay directory member")
		}
		pub, _ := hex.DecodeString(v.Public)
		if bytes.Equal(pub, make([]byte, 32)) {
			return Roster{}, errors.New("empty relay public key")
		}
		ids[v.ID] = true
		ips[ip] = true
		keys[v.Public] = true
		if v.ID == local.Node {
			if ip != local.IP || !bytes.Equal(pub, public) {
				return Roster{}, errors.New("directory self identity mismatch")
			}
			self = true
			if expires.Before(out.Expires) {
				out.Expires = expires
			}
		}
		out.Members = append(out.Members, Entry{boxrelay.Member{ID: v.ID, IP: ip, PublicKey: pub}, expires})
	}
	if !self {
		return Roster{}, errors.New("local member is missing from directory")
	}
	return out, nil
}

func Register(ctx context.Context, local Local, pub []byte) (Roster, error) {
	return register(ctx, local, pub, httpDirectory, directoryBase, signLocal)
}
func register(ctx context.Context, l Local, pub []byte, hc *http.Client, base string, sign func(Local, []byte) (string, error)) (Roster, error) {
	if !validHex(l.Node, 10) || !validHex(l.Network, 16) || !l.IP.Is4() || !l.IP.IsGlobalUnicast() || l.IfIndex <= 0 || len(pub) != 32 {
		return Roster{}, errors.New("invalid local relay registration")
	}
	if _, err := ecdh.X25519().NewPublicKey(pub); err != nil {
		return Roster{}, errors.New("invalid relay public key")
	}
	params := map[string]string{"network_id": l.Network, "node_id": l.Node}
	var c struct {
		Challenge string `json:"challenge"`
	}
	if err := post(ctx, hc, base, "challenge", params, &c); err != nil {
		return Roster{}, err
	}
	if !validHex(c.Challenge, 104) {
		return Roster{}, errors.New("invalid relay challenge")
	}
	key := hex.EncodeToString(pub)
	message := strings.Join([]string{"XTBOX-RELAY-1", l.Network, l.Node, l.IP.String(), key, c.Challenge}, "\n")
	sig, err := sign(l, []byte(message))
	if err != nil {
		// Only fixed diagnostic codes may cross this boundary. File paths and
		// details from the Windows security descriptor stay out of status data.
		switch err {
		case ErrIdentityDir, ErrIdentityFile, ErrIdentityACL, ErrIdentityKey:
			return Roster{}, err
		default:
			return Roster{}, ErrLocalIdentity
		}
	}
	params["challenge"], params["public_key"], params["ip"], params["signature"] = c.Challenge, key, l.IP.String(), sig
	// Start the local monotonic lease before the exchange to avoid extending
	// any peer's authority by network latency or the local wall-clock offset.
	start := time.Now()
	var r response
	if err = post(ctx, hc, base, "exchange", params, &r); err != nil {
		return Roster{}, err
	}
	return r.parse(l, pub, start)
}
