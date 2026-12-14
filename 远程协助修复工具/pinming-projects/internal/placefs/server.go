package placefs

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"golang.org/x/net/webdav"
)

// 固定本机端口，避免每次启动随机端口导致资源管理器缓存失效。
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

// Start 在 127.0.0.1:17820–17829 启动 WebDAV。
func Start(backend Backend) (*Server, error) {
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
	if ln == nil {
		return nil, fmt.Errorf("本机 WebDAV 端口 %d–%d 都被占用", DefaultPort, PortLast)
	}
	fs := New(backend)
	h := &webdav.Handler{
		FileSystem: fs,
		LockSystem: webdav.NewMemLS(),
		Logger: func(r *http.Request, err error) {
			if err != nil {
				log.Printf("placefs %s %s: %v", r.Method, r.URL.Path, err)
			}
		},
	}
	s := &Server{
		fs: fs,
		http: &http.Server{
			Handler:           h,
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
