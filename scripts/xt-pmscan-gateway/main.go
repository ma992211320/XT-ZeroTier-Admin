// Local-only disk-backed relay for authorized scan downloads. Nginx supplies the
// COS URL signed by the application, after device and share authorization.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const window = 256 * 1024

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*-[0-9]{6,12}\.cos\.ap-[a-z]+(-[0-9])?\.myqcloud\.com$`)
var objectName = regexp.MustCompile(`^/pm/[0-9]+/[0-9]{6}/[a-f0-9]{32}-[a-f0-9]{8}$`)

type gateway struct {
	host, dir string
	client    *http.Client
	slots     chan struct{}
}

// Names are unlinked immediately. The kernel frees the final disk pages on close
// even on process termination. Each transfer reuses one bounded disk window.
func spool(src io.Reader, dst io.Writer, size int64, file *os.File) error {
	b := make([]byte, window)
	for remain := size; remain > 0; {
		want := int64(len(b))
		if remain < want {
			want = remain
		}
		n, err := io.ReadFull(src, b[:want])
		if err != nil {
			return err
		}
		if _, err = file.WriteAt(b[:n], 0); err != nil {
			return err
		}
		if _, err = io.CopyN(dst, io.NewSectionReader(file, 0, int64(n)), int64(n)); err != nil {
			return err
		}
		remain -= int64(n)
	}
	return nil
}

func rangePart(v string) (start, end, total int64, ok bool) {
	parts := strings.Split(strings.TrimPrefix(v, "bytes "), "/")
	if len(parts) != 2 || !strings.HasPrefix(v, "bytes ") {
		return
	}
	ab := strings.Split(parts[0], "-")
	if len(ab) != 2 {
		return
	}
	a, e1 := strconv.ParseInt(ab[0], 10, 64)
	b, e2 := strconv.ParseInt(ab[1], 10, 64)
	t, e3 := strconv.ParseInt(parts[1], 10, 64)
	return a, b, t, e1 == nil && e2 == nil && e3 == nil && a >= 0 && b >= a && b < t
}

func wantedRange(v string, total int64) (a, b int64, ok bool) {
	if total <= 0 || !strings.HasPrefix(v, "bytes=") {
		return
	}
	s := strings.Split(strings.TrimPrefix(v, "bytes="), "-")
	if len(s) != 2 {
		return
	}
	if s[0] == "" {
		length, err := strconv.ParseInt(s[1], 10, 64)
		if err != nil || length <= 0 {
			return
		}
		if length > total {
			length = total
		}
		return total - length, total - 1, true
	}
	a, err := strconv.ParseInt(s[0], 10, 64)
	if err != nil || a < 0 || a >= total {
		return 0, 0, false
	}
	b = total - 1
	if s[1] != "" {
		end, err := strconv.ParseInt(s[1], 10, 64)
		if err != nil || end < a {
			return 0, 0, false
		}
		if end < b {
			b = end
		}
	}
	return a, b, true
}

func (g *gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != "GET" || r.Header.Get("X-Pm-Cos-Host") != g.host || !objectName.MatchString(r.URL.Path) || r.URL.Query().Get("q-signature") == "" {
		http.NotFound(w, r)
		return
	}
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	default:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "busy", 503)
		return
	}
	u := url.URL{Scheme: "https", Host: g.host, Path: r.URL.Path, RawQuery: r.URL.RawQuery}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		http.Error(w, "invalid", 400)
		return
	}
	rq := r.Header.Get("Range")
	if rq != "" {
		if len(rq) > 100 || strings.Contains(rq, ",") {
			http.Error(w, "unsupported range", 416)
			return
		}
		req.Header.Set("Range", rq)
	}
	res, err := g.client.Do(req)
	if err != nil {
		http.Error(w, "COS unavailable", 502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode == 416 {
		if v := res.Header.Get("Content-Range"); strings.HasPrefix(v, "bytes */") {
			w.Header().Set("Content-Range", v)
		}
		http.Error(w, "range unavailable", 416)
		return
	}
	if res.ContentLength < 0 || (rq == "" && res.StatusCode != 200) || (rq != "" && res.StatusCode != 206) {
		http.Error(w, "invalid COS response", 502)
		return
	}
	if rq != "" {
		cr := res.Header.Get("Content-Range")
		a, b, t, ok := rangePart(cr)
		wantA, wantB, valid := wantedRange(rq, t)
		if !ok || !valid || a != wantA || b != wantB || b-a+1 != res.ContentLength {
			http.Error(w, "invalid COS range", 502)
			return
		}
		w.Header().Set("Content-Range", cr)
	}
	f, err := os.CreateTemp(g.dir, "scan-*")
	if err != nil {
		http.Error(w, "temporary storage unavailable", 507)
		return
	}
	defer f.Close()
	if err = os.Remove(f.Name()); err != nil {
		http.Error(w, "temporary storage unavailable", 507)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	w.WriteHeader(res.StatusCode)
	if err = spool(res.Body, w, res.ContentLength, f); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func internalTransport(host string, ranges []netip.Prefix) *http.Transport {
	return &http.Transport{Proxy: nil, DisableCompression: true, MaxIdleConnsPerHost: 8, IdleConnTimeout: 60 * time.Second, ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 10 * time.Second, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			h, p, err := net.SplitHostPort(addr)
			if err != nil || h != host || p != "443" {
				return nil, errors.New("invalid COS endpoint")
			}
			lookup, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			ips, err := net.DefaultResolver.LookupNetIP(lookup, "ip4", h)
			if err != nil {
				return nil, err
			}
			d := net.Dialer{Timeout: 8 * time.Second}
			for _, ip := range ips {
				ip = ip.Unmap()
				for _, rg := range ranges {
					if rg.Contains(ip) {
						c, err := d.DialContext(lookup, "tcp4", net.JoinHostPort(ip.String(), p))
						if err == nil {
							return &timedConn{Conn: c}, nil
						}
						break
					}
				}
			}
			return nil, errors.New("no reachable private COS endpoint")
		}}
}

// Bound an idle read without imposing a total size-dependent transfer deadline.
type timedConn struct{ net.Conn }

func (c *timedConn) Read(p []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(90 * time.Second))
	return c.Conn.Read(p)
}

func main() {
	host := os.Getenv("PM_SCAN_COS_HOST")
	if !bucketName.MatchString(host) {
		log.Fatal("configure PM_SCAN_COS_HOST")
	}
	var allowed []netip.Prefix
	for _, cidr := range strings.Split(os.Getenv("PM_SCAN_COS_CIDRS"), ",") {
		v, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil || !v.Addr().Is4() || v.Bits() < 8 {
			log.Fatal("configure actual regional COS internal CIDRs")
		}
		allowed = append(allowed, v)
	}
	dir := os.Getenv("PM_SCAN_TMP")
	if dir == "" {
		dir = "/var/cache/xt-pmscan"
	}
	socket := os.Getenv("PM_SCAN_SOCKET")
	if socket == "" {
		socket = "/run/xt-pmscan/gateway.sock"
	}
	for _, p := range []string{dir, filepath.Dir(socket)} {
		if err := os.MkdirAll(p, 0750); err != nil {
			log.Fatal(err)
		}
	}
	// systemd owns the runtime directory; remove only a stale unix socket.
	if st, err := os.Lstat(socket); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			log.Fatal("unexpected socket path")
		}
		if c, e := net.DialTimeout("unix", socket, time.Second); e == nil {
			c.Close()
			log.Fatal("already listening")
		}
		if err = os.Remove(socket); err != nil {
			log.Fatal(err)
		}
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		log.Fatal(err)
	}
	defer l.Close()
	if err = os.Chmod(socket, 0660); err != nil {
		log.Fatal(err)
	}
	slots := 16
	if s := os.Getenv("PM_SCAN_SLOTS"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 256 {
			log.Fatal("invalid PM_SCAN_SLOTS")
		}
		slots = n
	}
	g := &gateway{host, dir, &http.Client{Transport: internalTransport(host, allowed), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, make(chan struct{}, slots)}
	server := &http.Server{Handler: g, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	fmt.Println("XT scan cloud gateway listening")
	log.Fatal(server.Serve(l))
}
