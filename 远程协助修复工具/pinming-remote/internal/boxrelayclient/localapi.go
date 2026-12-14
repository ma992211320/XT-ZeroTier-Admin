package boxrelayclient

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
)

var (
	ErrLocalService  = errors.New("service_unavailable")
	ErrLocalConfig   = errors.New("config_unavailable")
	ErrLocalToken    = errors.New("token_unavailable")
	ErrLocalPort     = errors.New("port_unavailable")
	ErrLocalEndpoint = errors.New("endpoint_unverified")
	ErrLocalIdentity = errors.New("identity_unavailable")
	ErrIdentityDir   = errors.New("identity_directory_unavailable")
	ErrIdentityFile  = errors.New("identity_file_unavailable")
	ErrIdentityACL   = errors.New("identity_permissions_unverified")
	ErrIdentityKey   = errors.New("identity_key_mismatch")
	ErrLocalAPI      = errors.New("api_unavailable")
	ErrLocalAdapters = errors.New("adapter_unavailable")
	ErrLocalResponse = errors.New("invalid_response")
)

func queryLocalAPI(ctx context.Context, port uint16, tokenFile []byte, verify func(net.Conn) bool) ([]byte, []byte, error) {
	token := bytes.TrimSpace(tokenFile)
	if len(token) == 0 || len(token) > 128 {
		return nil, nil, ErrLocalToken
	}
	for _, b := range token {
		if !(b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z') {
			return nil, nil, ErrLocalToken
		}
	}
	if port == 0 {
		return nil, nil, ErrLocalPort
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	transport := &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
			if target != address {
				return nil, ErrLocalAPI
			}
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp4", address)
			if err != nil {
				return nil, err
			}
			if !verify(c) {
				c.Close()
				return nil, ErrLocalEndpoint
			}
			return c, nil
		},
	}
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	get := func(path string) ([]byte, error) {
		const max = 1 << 20
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+path, nil)
		if err != nil {
			return nil, ErrLocalAPI
		}
		req.Header.Set("X-ZT1-Auth", string(token))
		resp, err := client.Do(req)
		if errors.Is(err, ErrLocalEndpoint) {
			return nil, ErrLocalEndpoint
		}
		if err != nil {
			return nil, ErrLocalAPI
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, ErrLocalAPI
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
		if err != nil || len(body) > max {
			return nil, ErrLocalAPI
		}
		return body, nil
	}
	info, err := get("/status")
	if err != nil {
		return nil, nil, err
	}
	networks, err := get("/network")
	return info, networks, err
}

// MIB_TCPTABLE_OWNER_PID contains a count followed by fixed six-DWORD rows.
// IPv4 addresses and the first two bytes of each port DWORD are network-order.
func ownsLoopback(table []byte, clientPort, serverPort int, pid uint32) bool {
	const rowSize = 24
	const established = 5
	const loopback = 0x7f000001
	if len(table) < 4 || uint64(binary.LittleEndian.Uint32(table))*rowSize > uint64(len(table)-4) {
		return false
	}
	count := int(binary.LittleEndian.Uint32(table))
	for i := 0; i < count; i++ {
		row := table[4+i*rowSize:]
		if binary.LittleEndian.Uint32(row) == established &&
			binary.BigEndian.Uint32(row[4:]) == loopback &&
			int(binary.BigEndian.Uint16(row[8:])) == serverPort &&
			binary.BigEndian.Uint32(row[12:]) == loopback &&
			int(binary.BigEndian.Uint16(row[16:])) == clientPort &&
			binary.LittleEndian.Uint32(row[20:]) == pid {
			return true
		}
	}
	return false
}
