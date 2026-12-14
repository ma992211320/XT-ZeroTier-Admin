package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"pinming-projects/internal/proto"
)

// videoHub 在本机开一个只给播放器用的地址，把拖动进度转成向储存端要片段。
type videoHub struct {
	cli *struct {
		base   func() string
		secret func() string
		ok     func() bool
	}

	mu     sync.Mutex
	ln     net.Listener
	server *http.Server
	closed bool
	addr   string
	http   *http.Client
	tokens map[string]videoTicket
}

type videoTicket struct {
	FileID    string
	DrivePath string
	Name      string
}

func newVideoHub(base, secret func() string, ok func() bool, rt http.RoundTripper) *videoHub {
	return &videoHub{
		cli: &struct {
			base, secret func() string
			ok           func() bool
		}{base, secret, ok},
		http:   &http.Client{Timeout: 0, Transport: rt}, // 同用户端，局域网直连时播放也走局域网
		tokens: map[string]videoTicket{},
	}
}

func (h *videoHub) ensure() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return fmt.Errorf("储存端连接已关闭")
	}
	if h.ln != nil {
		return nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("无法打开播放地址: %w", err)
	}
	h.ln = ln
	h.addr = ln.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/v/", h.serve)
	h.server = &http.Server{Handler: mux}
	go h.server.Serve(ln)
	return nil
}

func (h *videoHub) close() {
	h.mu.Lock()
	h.closed = true
	clear(h.tokens)
	server, listener := h.server, h.ln
	h.mu.Unlock()
	if server != nil {
		_ = server.Close()
	}
	if listener != nil {
		_ = listener.Close()
	}
}

func (h *videoHub) url(fileID, drivePath, name string) (string, error) {
	if h.cli == nil || h.cli.ok == nil || !h.cli.ok() {
		return "", fmt.Errorf("还没连接储存端")
	}
	if strings.TrimSpace(fileID) == "" && strings.TrimSpace(drivePath) == "" {
		return "", fmt.Errorf("没有指定视频")
	}
	if err := h.ensure(); err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return "", fmt.Errorf("储存端连接已关闭")
	}
	key := fileID + "\x1f" + drivePath
	tok := ""
	for id, t := range h.tokens {
		if t.FileID+"\x1f"+t.DrivePath == key {
			tok = id
			t.Name = name
			h.tokens[id] = t
			break
		}
	}
	if tok == "" {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		tok = hex.EncodeToString(buf)
		h.tokens[tok] = videoTicket{FileID: fileID, DrivePath: drivePath, Name: name}
	}
	return "http://" + h.addr + "/v/" + tok, nil
}

func (h *videoHub) serve(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimPrefix(r.URL.Path, "/v/")
	h.mu.Lock()
	ticket, ok := h.tokens[tok]
	base := ""
	secret := ""
	if h.cli != nil {
		if h.cli.base != nil {
			base = h.cli.base()
		}
		if h.cli.secret != nil {
			secret = h.cli.secret()
		}
	}
	h.mu.Unlock()
	if !ok || base == "" {
		http.Error(w, "播放地址已失效", http.StatusNotFound)
		return
	}
	remote := base + "/api/download?f=" + url.QueryEscape(ticket.FileID)
	if ticket.DrivePath != "" {
		remote = base + "/api/drive/download?path=" + url.QueryEscape(ticket.DrivePath)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, remote, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	req.Header.Set(proto.FeatureHeader, proto.FeatureScan)
	resp, err := h.http.Do(req)
	if err != nil {
		http.Error(w, "无法连接储存端", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	copyVideoHeader(w.Header(), resp.Header, ticket.Name)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func copyVideoHeader(dst, src http.Header, name string) {
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := src.Get(k); v != "" {
			dst.Set(k, v)
		}
	}
	if dst.Get("Content-Type") == "" || strings.Contains(dst.Get("Content-Type"), "json") || strings.Contains(dst.Get("Content-Type"), "octet-stream") {
		dst.Set("Content-Type", videoContentType(name))
	}
	if dst.Get("Accept-Ranges") == "" {
		dst.Set("Accept-Ranges", "bytes")
	}
}

func videoContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	default:
		return "video/mp4"
	}
}
