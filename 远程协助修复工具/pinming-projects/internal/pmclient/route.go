package pmclient

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
	"pinming-projects/internal/winsys"
)

// 局域网直连：储存端和用户端在同一路由器下时不绕 ZeroTier，
// 速度只受网线限制（百兆/千兆/万兆）。
//
// URL 始终写 ZeroTier 主地址，换线路在拨号这一层做：局域网通了就把连接拨到局域网 IP，
// 拨不通当场改拨主地址。请求还没发出去，不会重复提交；上传下载、映射盘、网盘都自动受益。
//
// 切到局域网前先用 /api/route/prove 验身份：对方要用本机令牌的哈希答对随机数，
// 冒充者答不上来，令牌就不会发给它；两个办公室都用 192.168.1.x 也不会连错机器。

const (
	routeRecheck   = time.Minute      // 每分钟重新确认一次线路还通
	routeRemeasure = 10 * time.Minute // 每 10 分钟重新测一次哪条最快
	lanDialWait    = 2 * time.Second  // 局域网拨号等这么久，不通就回虚拟网
	routeProveTTL  = 3 * time.Second
	speedBytes     = 4 << 20 // 每条线测 4 MiB
	speedTimeout   = 6 * time.Second
	lanPreference  = 1.2 // 局域网要慢过虚拟网 20% 才放弃，免得来回跳
)

// 本机网卡与私有地址判断，测试里替换
var (
	localAddrsFn = winsys.AllIPv4Addrs
	lanIPOK      = winsys.IsPrivateIPv4
)

type lanRoute struct {
	mu         sync.RWMutex
	host       string // 已验明身份的局域网 IP；空表示走主地址
	checkedAt  time.Time
	measuredAt time.Time
	lastAdv    string
	busy       atomic.Bool
}

func (c *Client) newTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if c.session != nil {
		t.Proxy = nil
	}
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		probe := probeFromContext(ctx)
		if lan := c.lanFor(addr); lan != "" {
			lctx, cancel := context.WithTimeout(ctx, lanDialWait)
			conn, err := c.dialStorage(lctx, d, network, lan, "lan", probe)
			cancel()
			if err == nil {
				return conn, nil
			}
			c.dropLAN("局域网连不上（" + err.Error() + "），改走 ZeroTier")
		}
		route := "zt"
		if probe != nil && !strings.EqualFold(probe.report.Target, addr) {
			route = "proxy_or_other"
		}
		if c.session != nil && addr == net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port)) {
			return c.dialStorageAlternatives(ctx, d, network, addr, probe)
		}
		return c.dialStorage(ctx, d, network, addr, route, probe)
	}
	return t
}

// Storage identity probes must not trigger the business request's HTTP trace.
type storageProofContext struct{ context.Context }

func (storageProofContext) Value(any) any { return nil }

func (c *Client) dialStorage(ctx context.Context, d *net.Dialer, network, address, route string, probe *ConnectionProbe) (net.Conn, error) {
	if ctx.Value(authenticatedStorageRequest{}) != nil {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		proofCtx, release := c.bindSessionContext(ctx)
		defer release()
		// A new socket can land on a reassigned address, including an
		// immediate fallback from an unreachable LAN endpoint.
		if err := c.verifyStorageAddress(storageProofContext{proofCtx}, host, c.cfg.Port); err != nil {
			return nil, err
		}
	}
	return dialConnectionProbe(ctx, d, network, address, route, probe)
}

func dialConnectionProbe(ctx context.Context, dialer *net.Dialer, network, address, route string, probe *ConnectionProbe) (net.Conn, error) {
	if probe == nil {
		return dialer.DialContext(ctx, network, address)
	}
	safeAddress := safeProbeAddress(address)
	probe.add(probeEvent{Stage: "dial_start", Route: route, Address: safeAddress})
	conn, err := dialer.DialContext(ctx, network, address)
	if conn != nil {
		safeAddress = safeProbeAddress(conn.RemoteAddr().String())
	}
	probe.add(probeEvent{Stage: "dial_done", Route: route, Address: safeAddress, Cause: safeProbeError(err)})
	return conn, err
}

// Transport 用户端访问储存端都应走这个，才能自动用上局域网直连。
func (c *Client) Transport() http.RoundTripper {
	if c.session != nil {
		return sessionTransport{client: c}
	}
	return c.transport
}

// lanFor 拨的是主地址且局域网已验过时，返回局域网地址。
func (c *Client) lanFor(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != c.cfg.Host || port != strconv.Itoa(c.cfg.Port) {
		return ""
	}
	c.route.mu.RLock()
	defer c.route.mu.RUnlock()
	if c.route.host == "" {
		return ""
	}
	return net.JoinHostPort(c.route.host, port)
}

func (c *Client) setLAN(host, why string) {
	c.route.mu.Lock()
	changed := c.route.host != host
	c.route.host = host
	c.route.checkedAt = time.Now()
	c.route.mu.Unlock()
	if changed {
		if c.session != nil {
			c.session.verified.Store(false)
		}
		// 空闲长连接还连着旧线路，关掉让后面的请求按新线路拨
		c.transport.CloseIdleConnections()
		log.Printf("储存端线路: %s", why)
	}
}

func (c *Client) dropLAN(why string) {
	c.route.mu.RLock()
	on := c.route.host != ""
	c.route.mu.RUnlock()
	if on {
		c.setLAN("", why)
	}
}

// Route 当前线路：lan 局域网直连 / zt 虚拟网；host 为实际连的 IP。
func (c *Client) Route() (mode, host string) {
	c.route.mu.RLock()
	defer c.route.mu.RUnlock()
	if c.route.host != "" {
		return "lan", c.route.host
	}
	if c.session != nil {
		c.session.routeMu.Lock()
		defer c.session.routeMu.Unlock()
		if hot := c.session.hot; hot != nil {
			if active := hot.active.Load(); active != nil {
				return "zt", active.host
			}
		}
	}
	return "zt", c.cfg.Host
}

// RefreshRoute 自动挑最快的线路：先验明哪些局域网地址真是本储存端，
// 再把虚拟网和这些局域网地址各测一次速，走最快的。用户什么都不用管。
// advertised 为空时用上次记下的。一分钟内重复调用直接返回；force 跳过这个间隔。
func (c *Client) RefreshRoute(ctx context.Context, advertised []string, force bool) {
	if !c.Configured() || c.cfg.Secret == "" || c.cfg.DeviceID == "" {
		return
	}
	ctx, release := c.bindSessionContext(ctx)
	defer release()
	key := c.ServerKey()
	c.cfgMu.Lock()
	dirty := false
	if advertised == nil {
		advertised = append([]string(nil), c.cfg.LANAddrs...)
	} else if !sameStrings(advertised, c.cfg.LANAddrs) {
		// 记下来：下次 ZeroTier 没起来时还能直接试局域网
		c.cfg.LANAddrs = append([]string(nil), advertised...)
		dirty = true
	}
	c.cfgMu.Unlock()
	if dirty {
		_ = c.SaveConfig()
	}
	adv := joinKey(advertised)
	c.route.mu.RLock()
	fresh := time.Since(c.route.checkedAt) < routeRecheck && c.route.lastAdv == adv
	advChanged := c.route.lastAdv != adv
	c.route.mu.RUnlock()
	if fresh && !force {
		return
	}
	if !c.route.busy.CompareAndSwap(false, true) {
		return
	}
	defer c.route.busy.Store(false)

	var proven []string
	for _, ip := range lanCandidates(advertised, localAddrsFn()) {
		if err := c.proveLAN(ctx, ip); err == nil {
			proven = append(proven, ip)
		}
	}
	if c.ServerKey() != key {
		return // 测的过程中切了储存端，结果作废
	}
	c.route.mu.Lock()
	c.route.lastAdv = adv
	c.route.checkedAt = time.Now()
	cur := c.route.host
	stale := force || advChanged || time.Since(c.route.measuredAt) > routeRemeasure
	c.route.mu.Unlock()

	if len(proven) == 0 {
		c.dropLAN("同一局域网里没找到储存端，走 ZeroTier")
		return
	}
	curOK := cur == "" || contains(proven, cur)
	if !stale && curOK {
		return // 当前线路还通，测速结果也不旧
	}

	best, why := c.pickFastest(ctx, proven)
	if c.ServerKey() != key {
		return
	}
	c.route.mu.Lock()
	c.route.measuredAt = time.Now()
	c.route.mu.Unlock()
	c.setLAN(best, why)
}

// pickFastest 虚拟网和每个局域网地址各测一次，返回最快的局域网 IP（空表示走虚拟网）。
// 测不出速度（旧储存端、超时）时局域网优先。
func (c *Client) pickFastest(ctx context.Context, lans []string) (string, string) {
	zt := c.measure(ctx, c.cfg.Host)
	best, bestBps := "", zt
	note := "测速 ZeroTier " + fmtMbps(zt)
	for _, ip := range lans {
		bps := c.measure(ctx, ip)
		note += "，局域网 " + ip + " " + fmtMbps(bps)
		switch {
		case best == "" && (bps*lanPreference >= bestBps || bps == 0 && zt == 0):
			best, bestBps = ip, bps
		case best != "" && bps > bestBps:
			best, bestBps = ip, bps
		}
	}
	if best == "" {
		return "", note + " → 走 ZeroTier"
	}
	return best, note + " → 局域网直连 " + best
}

// measure 从某个地址拉一段测速数据，返回字节/秒；失败返回 0。
// 直接拨这个 IP（不经线路映射），只在主地址和已验身份的局域网地址上调用。
func (c *Client) measure(ctx context.Context, ip string) float64 {
	ctx, cancel := context.WithTimeout(ctx, speedTimeout)
	defer cancel()
	if err := c.verifyStorageAddress(ctx, ip, c.cfg.Port); err != nil {
		return 0
	}
	u := "http://" + net.JoinHostPort(ip, strconv.Itoa(c.cfg.Port)) +
		"/api/route/speed?bytes=" + strconv.Itoa(speedBytes)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
	start := time.Now()
	hc := &http.Client{}
	if c.session != nil {
		hc = directStorageHTTP(0)
		defer hc.CloseIdleConnections()
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0
	}
	n, _ := io.Copy(io.Discard, resp.Body)
	el := time.Since(start).Seconds()
	if n < speedBytes/2 || el <= 0 {
		return 0
	}
	return float64(n) / el
}

func fmtMbps(bps float64) string {
	if bps <= 0 {
		return "测不出"
	}
	return strconv.Itoa(int(bps*8/1e6+0.5)) + " Mbps"
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// proveLAN 让局域网地址上的服务证明它就是我们注册过的储存端。
func (c *Client) proveLAN(ctx context.Context, ip string) error {
	nb := make([]byte, 16)
	if _, err := rand.Read(nb); err != nil {
		return err
	}
	nonce := hex.EncodeToString(nb)
	ctx, cancel := context.WithTimeout(ctx, routeProveTTL)
	defer cancel()
	if err := c.verifyStorageAddress(ctx, ip, c.cfg.Port); err != nil {
		return err
	}
	base := "http://" + net.JoinHostPort(ip, strconv.Itoa(c.cfg.Port))
	var out proto.RouteProveResp
	// 直接拨这个 IP，不经主地址映射；也不带令牌
	hc := &http.Client{}
	if c.session != nil {
		hc = directStorageHTTP(0)
		defer hc.CloseIdleConnections()
	}
	err := postJSON(ctx, hc, base+"/api/route/prove",
		proto.RouteProveReq{DeviceID: c.cfg.DeviceID, Nonce: nonce}, &out)
	if err != nil {
		return err
	}
	want := routeProveMAC(store.HashToken(c.cfg.Secret), nonce)
	if !hmac.Equal([]byte(out.MAC), []byte(want)) {
		return errNotOurServer
	}
	return nil
}

// routeProveMAC 与储存端 srv.RouteProveMAC 同口径。
func routeProveMAC(tokenHash, nonce string) string {
	m := hmac.New(sha256.New, []byte(tokenHash))
	m.Write([]byte(proto.RouteProveLabel + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// postJSON 发 JSON 并解出储存端信封里的 Data。
func postJSON(ctx context.Context, hc *http.Client, url string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env proto.Resp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&env); err != nil {
		return err
	}
	if !env.Success {
		return routeErr(env.Message)
	}
	raw, err := json.Marshal(env.Data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

type routeErr string

func (e routeErr) Error() string { return string(e) }

const errNotOurServer = routeErr("这个局域网地址上不是本储存端")

// lanCandidates 挑出与本机某张真实网卡同网段的储存端局域网地址。
// 双方都要认为对方在自己的网段里；本机自己的 IP、虚拟网卡一律跳过。
func lanCandidates(advertised []string, local []winsys.ZTAddr) []string {
	mine := map[string]bool{}
	for _, l := range local {
		mine[l.IP.String()] = true
	}
	var out []string
	for _, a := range advertised {
		ip, srvNet, err := net.ParseCIDR(a)
		if err != nil || ip.To4() == nil || mine[ip.String()] || !lanIPOK(ip) {
			continue
		}
		for _, l := range local {
			if winsys.IsVirtualIface(l.Iface) {
				continue
			}
			_, myNet, err := net.ParseCIDR(l.CIDR)
			if err != nil {
				continue
			}
			if srvNet.Contains(l.IP) && myNet.Contains(ip) {
				out = append(out, ip.String())
				break
			}
		}
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func joinKey(a []string) string {
	s := ""
	for _, x := range a {
		s += x + ","
	}
	return s
}
