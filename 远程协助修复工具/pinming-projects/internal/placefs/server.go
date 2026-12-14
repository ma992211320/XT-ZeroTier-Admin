package placefs

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/webdav"

	"pinming-projects/internal/proto"
)

// 优先使用固定端口，减少资源管理器缓存的变化。
// 17820 避开储存端 API 的 7820。
const (
	DefaultPort = 17820
	PortLast    = 17829
)

// Server 只监听 127.0.0.1 的 WebDAV，给本机资源管理器当入口。
type Server struct {
	fs   *FS
	http *http.Server
	ln   net.Listener
	port int
}

type propfindKey struct{}

// A single PROPFIND repeatedly looks up the same parents while writing attributes.
type propfindSnapshot struct {
	shares []proto.Share
	scans  map[string]scanCache
}

func networkPlaceHandler(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "PROPFIND":
			ctx := context.WithValue(r.Context(), propfindKey{}, &propfindSnapshot{scans: make(map[string]scanCache)})
			r = r.WithContext(ctx)
		case http.MethodHead:
			w.Header().Set("Content-Type", fileContentType(r.URL.Path))
		case http.MethodGet:
			if r.Header.Get("Range") != "" {
				w.Header().Set("Content-Type", fileContentType(r.URL.Path))
			}
		}
		h.ServeHTTP(w, r)
	})
}

func scopedPlaceHandler(prefix string, next http.Handler) http.Handler {
	if prefix == "" {
		return next
	}
	// Explorer may check the DAV root before opening the scoped share.
	// The root contains no storage files and doesn't route into a tab.
	root := &webdav.Handler{FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && (r.Method == http.MethodOptions || r.Method == "PROPFIND") {
			root.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Start starts WebDAV on a loopback port.
func Start(backend Backend) (*Server, error) {
	return StartScoped(backend, "")
}

// StartScoped limits WebDAV requests to this storage's root path.
func StartScoped(backend Backend, prefix string) (*Server, error) {
	if backend == nil {
		return nil, fmt.Errorf("缺少后端")
	}
	var ln net.Listener
	var err error
	for port := DefaultPort; port <= PortLast; port++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			break
		}
	}
	if ln == nil && prefix != "" {
		// Scoped shortcuts include the storage key in the URL, so another
		// local port is safe when the preferred range has no free ports.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if ln == nil {
		return nil, fmt.Errorf("无法在本机启动 WebDAV: %w", err)
	}
	fs := New(backend)
	h := &webdav.Handler{
		Prefix:     prefix,
		FileSystem: fs,
		LockSystem: webdav.NewMemLS(),
		Logger: func(r *http.Request, err error) {
			if err != nil {
				log.Printf("placefs %s %s: %v", r.Method, r.URL.Path, err)
			}
		},
	}
	handler := networkPlaceHandler(h)
	if api, ok := backend.(cloudReader); ok {
		handler = &cloudPlaceHandler{fs: fs, api: api, next: handler, prefix: prefix, recent: make(map[string]cloudLease)}
	}
	if access, ok := backend.(interface{ AllowPlaceMethod(string) bool }); ok {
		serve := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !access.AllowPlaceMethod(r.Method) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			serve.ServeHTTP(w, r)
		})
	}
	s := &Server{
		fs: fs,
		http: &http.Server{
			Handler:           scopedPlaceHandler(prefix, handler),
			ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout:       5 * time.Minute,
		},
		ln:   ln,
		port: ln.Addr().(*net.TCPAddr).Port,
	}
	go func() {
		if err := s.http.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("placefs 服务退出: %v", err)
		}
	}()
	return s, nil
}

// Port 本机监听端口。
func (s *Server) Port() int { return s.port }

// Addr 形如 127.0.0.1:12345。
func (s *Server) Addr() string {
	if s == nil || s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Close 停止服务。
func (s *Server) Close() error {
	if s == nil || s.http == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.http.Shutdown(ctx)
}
