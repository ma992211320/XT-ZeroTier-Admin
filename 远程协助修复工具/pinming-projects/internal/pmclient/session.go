package pmclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pinming-projects/internal/proto"
)

// ErrStorageIdentityChanged means the selected address no longer identifies the saved storage.
var ErrStorageIdentityChanged = errors.New("此地址上的储存端已更换，请重新选择并连接")

type storageSession struct {
	ctx         context.Context
	cancel      context.CancelFunc
	persist     func(Config) error
	probeMu     sync.Mutex
	verified    atomic.Bool
	routeMu     sync.Mutex
	backupHosts []string
	lastHost    string
	hot         *hotStorageRoutes
}

// NewSession isolates configuration, transport, identity and route state for one storage.
// The callback receives a detached snapshot. A nil callback keeps updates in memory.
func NewSession(defaults *Config, server KnownServer, persist func(Config) error) *Client {
	cfg := cloneConfig(defaults)
	cfg.Host, cfg.Port, cfg.InstallID = strings.TrimSpace(server.Host), server.Port, server.InstallID
	if cfg.Port == 0 {
		cfg.Port = proto.DefaultAPIPort
	}
	cfg.LANAddrs = append([]string(nil), server.LANAddrs...)
	ctx, cancel := context.WithCancel(context.Background())
	return newClient(cfg, &storageSession{ctx: ctx, cancel: cancel, persist: persist, backupHosts: slices.Clone(server.BackupHosts)})
}

// SetBackupHosts updates explicitly configured alternatives within this storage session.
func (c *Client) SetBackupHosts(hosts []string) {
	if c.session == nil {
		return
	}
	c.session.routeMu.Lock()
	changed := !slices.Equal(c.session.backupHosts, hosts)
	if changed {
		c.session.backupHosts = slices.Clone(hosts)
		c.session.lastHost = ""
		c.session.stopHotRoutesLocked()
	}
	c.session.routeMu.Unlock()
	if changed {
		c.CloseIdleConnections()
	}
}

// Close cancels the session's network requests and releases idle connections.
func (c *Client) Close() {
	if c.session != nil {
		c.session.cancel()
		c.session.routeMu.Lock()
		c.session.stopHotRoutesLocked()
		c.session.routeMu.Unlock()
	}
	c.CloseIdleConnections()
}

// SaveConfig persists the current settings through the client's persistence policy.
func (c *Client) SaveConfig() error {
	if c.session != nil {
		if err := c.session.ctx.Err(); err != nil {
			return err
		}
		if c.session.persist == nil {
			return nil
		}
	}
	c.persistMu.Lock()
	defer c.persistMu.Unlock()
	c.cfgMu.Lock()
	snapshot := cloneConfig(c.cfg)
	c.cfgMu.Unlock()
	if c.session != nil {
		return c.session.persist(*snapshot)
	}
	return SaveConfig(snapshot)
}

// UpdateConfig updates application preferences and persists them. A session's
// endpoint and device credentials can only be set when creating the session.
func (c *Client) UpdateConfig(update func(*Config)) error {
	c.cfgMu.Lock()
	if c.session == nil {
		update(c.cfg)
	} else {
		cfg := cloneConfig(c.cfg)
		update(cfg)
		c.cfg.LastSave = cfg.LastSave
		c.cfg.AddNetworkPlaces = cfg.AddNetworkPlaces
		c.cfg.NetworkPlaces = cfg.NetworkPlaces
		c.cfg.PlacesMigrated = cfg.PlacesMigrated
		c.cfg.ZeroTierNetworkID = cfg.ZeroTierNetworkID
		c.cfg.DriveFolder = cfg.DriveFolder
		c.cfg.DriveSync = cfg.DriveSync
		c.cfg.DriveServer = cfg.DriveServer
	}
	c.cfgMu.Unlock()
	return c.SaveConfig()
}

func (c *Client) requireSessionEndpoint(host string, port int, installID string) error {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	if strings.TrimSpace(host) != c.cfg.Host || port != c.cfg.Port {
		return fmt.Errorf("此标签已绑定储存端，请在独立标签打开另一个地址")
	}
	if installID != "" && installID != c.cfg.InstallID {
		return ErrStorageIdentityChanged
	}
	return nil
}

func (c *Client) verifySessionReply(hello proto.DiscoverReply) error {
	c.session.routeMu.Lock()
	hasBackups := len(c.session.backupHosts) != 0
	c.session.routeMu.Unlock()
	c.cfgMu.Lock()
	expected := c.cfg.InstallID
	err := checkStorageHello(hello, expected)
	if err == nil && hasBackups && expected == "" {
		c.cfg.InstallID = hello.InstallID
	}
	c.cfgMu.Unlock()
	c.session.verified.Store(err == nil)
	if err != nil {
		c.CloseIdleConnections()
	}
	return err
}

func checkStorageHello(hello proto.DiscoverReply, expected string) error {
	if hello.Magic != proto.DiscoverMagic {
		return errors.New("此地址没有返回有效的储存端信息")
	}
	if expected != "" && hello.InstallID != expected {
		return ErrStorageIdentityChanged
	}
	if hello.APIVersion != proto.APIVersion {
		return fmt.Errorf("储存端协议版本 %d，用户端是 %d，请把两端升级到同一版本", hello.APIVersion, proto.APIVersion)
	}
	return nil
}

func noStorageRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func directStorageHTTP(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: noStorageRedirect}
}

// ProbeStorage uses the selected endpoint's public Hello to identify a storage
// without sending credentials or following redirects.
func ProbeStorage(ctx context.Context, host string, port int) (proto.DiscoverReply, error) {
	var reply proto.DiscoverReply
	host = strings.TrimSpace(host)
	if port == 0 {
		port = proto.DefaultAPIPort
	}
	if host == "" || port < 1 || port > 65535 || strings.ContainsAny(host, "/?#@") {
		return reply, errors.New("储存端地址或端口无效")
	}
	endpoint := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/api/hello"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return reply, err
	}
	hc := directStorageHTTP(8 * time.Second)
	defer hc.CloseIdleConnections()
	resp, err := hc.Do(req)
	if err != nil {
		return reply, fmt.Errorf("连不上储存端 %s：%w", host, err)
	}
	defer resp.Body.Close()
	return readStorageHello(resp)
}

func readStorageHello(resp *http.Response) (proto.DiscoverReply, error) {
	var result struct {
		Success bool                `json:"success"`
		Data    proto.DiscoverReply `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result) != nil || !result.Success {
		return proto.DiscoverReply{}, fmt.Errorf("储存端没有返回有效信息（HTTP %d）", resp.StatusCode)
	}
	return result.Data, checkStorageHello(result.Data, "")
}

func (c *Client) verifyStorageAddress(ctx context.Context, host string, port int) error {
	if c.session == nil {
		return nil
	}
	hello, err := ProbeStorage(ctx, host, port)
	if err != nil {
		return err
	}
	c.cfgMu.Lock()
	expected := c.cfg.InstallID
	c.cfgMu.Unlock()
	return checkStorageHello(hello, expected)
}

func (c *Client) bindSessionContext(parent context.Context) (context.Context, context.CancelFunc) {
	if c.session == nil {
		return parent, func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	if c.session.ctx.Err() != nil {
		cancel()
	}
	stop := context.AfterFunc(c.session.ctx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

type sessionTransport struct {
	client *Client
}

type authenticatedStorageRequest struct{}

func (t sessionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c := t.client
	ctx, release := c.bindSessionContext(req.Context())
	fail := func(err error) (*http.Response, error) {
		release()
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if req.URL.Scheme != "http" || req.URL.User != nil || req.URL.Host != net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port)) {
		return fail(errors.New("请求地址与当前储存端不符"))
	}
	request := req.Clone(ctx)
	if req.Method == http.MethodGet && req.URL.Path == "/api/hello" {
		request.Header.Del("Authorization")
	} else {
		if err := c.confirmSession(ctx); err != nil {
			return fail(err)
		}
		request = request.WithContext(context.WithValue(ctx, authenticatedStorageRequest{}, true))
	}
	transport := http.RoundTripper(c.transport)
	if hot := c.hotRoutes(); hot != nil && c.lanFor(req.URL.Host) == "" {
		transport = hot
	}
	resp, err := transport.RoundTrip(request)
	if err != nil {
		release()
		c.session.verified.Store(false)
		return nil, err
	}
	resp.Body = &sessionResponseBody{ReadCloser: resp.Body, release: release}
	return resp, nil
}

func (c *Client) confirmSession(ctx context.Context) error {
	if c.session.verified.Load() {
		return nil
	}
	c.session.probeMu.Lock()
	defer c.session.probeMu.Unlock()
	if c.session.verified.Load() {
		return nil
	}
	_, err := c.HelloCtx(ctx)
	return err
}

type sessionResponseBody struct {
	io.ReadCloser
	release func()
}

func (b *sessionResponseBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}
