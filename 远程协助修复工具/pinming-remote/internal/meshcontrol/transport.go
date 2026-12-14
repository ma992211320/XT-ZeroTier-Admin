// Package meshcontrol keeps the authenticated control service reachable without
// relying on the application's DNS or a third-party proxy. TLS still verifies
// the original hostname before any authorization header is transmitted.
package meshcontrol

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"
)

type Dial func(context.Context, string, string) (net.Conn, error)

func Transport(host string, ips []string, dial Dial) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DisableKeepAlives = true
	t.DialContext = dial
	t.DialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		name, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		targets := []string{address}
		if name == host {
			targets = nil
			for _, ip := range ips {
				if net.ParseIP(ip).To4() != nil {
					targets = append(targets, net.JoinHostPort(ip, port))
				}
			}
		}
		var last error
		for _, target := range targets {
			attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
			conn, e := dial(attempt, "tcp4", target)
			if e == nil {
				config := &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12}
				if t.TLSClientConfig != nil {
					config = t.TLSClientConfig.Clone()
					config.ServerName = name
				}
				secure := tls.Client(conn, config)
				e = secure.HandshakeContext(attempt)
				if e == nil {
					cancel()
					return secure, nil
				}
				conn.Close()
			}
			cancel()
			last = e
			if ctx.Err() != nil {
				break
			}
		}
		if last == nil {
			last = fmt.Errorf("控制服务无可用的已配置地址")
		}
		return nil, last
	}
	return t
}
