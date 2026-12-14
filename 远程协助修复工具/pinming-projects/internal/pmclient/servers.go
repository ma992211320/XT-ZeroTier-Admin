package pmclient

import (
	"net"
	"sort"
	"strconv"
	"time"

	"pinming-projects/internal/proto"
)

// 多台储存端：用户按名字切换，不用记 IP。按安装 ID 认人，
// 同一台储存端不管从虚拟网还是局域网连、IP 变没变，都是同一条记录、同一份授权。

// ServerKey 当前储存端的标识：有安装 ID 用安装 ID，否则用地址。传输任务、网盘同步按它归属。
func (c *Client) ServerKey() string {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	return c.serverKeyLocked()
}

func (c *Client) serverKeyLocked() string {
	if c.cfg.InstallID != "" {
		return c.cfg.InstallID
	}
	if c.cfg.Host == "" {
		return ""
	}
	return net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
}

// ServerName 按标识查名字，界面提示「属于哪台储存端」用。
func (c *Client) ServerName(key string) string {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	for _, s := range c.cfg.Servers {
		if s.InstallID == key && s.Name != "" {
			return s.Name
		}
	}
	return key
}

// NoteServer 连上后记下这台储存端。返回 true 表示这个地址上换了一台储存端
// （比如 IP 被另一台占了），调用方要像切换储存端一样收拾现场。
func (c *Client) NoteServer(hello proto.DiscoverReply) (changed bool) {
	if hello.InstallID == "" {
		return false // 旧储存端或还没激活：仍按地址认
	}
	c.cfgMu.Lock()
	changed = c.cfg.InstallID != "" && c.cfg.InstallID != hello.InstallID
	if changed && c.session != nil {
		c.cfgMu.Unlock()
		return false
	}
	dirty := c.cfg.InstallID != hello.InstallID
	c.cfg.InstallID = hello.InstallID
	ks := KnownServer{
		InstallID: hello.InstallID, Name: hello.ServerName,
		Host: c.cfg.Host, Port: c.cfg.Port, LANAddrs: append([]string(nil), hello.LANAddrs...),
		LastUsed: time.Now().Format("2006-01-02"),
	}
	found := false
	for i := range c.cfg.Servers {
		old := &c.cfg.Servers[i]
		if old.InstallID != ks.InstallID {
			continue
		}
		found = true
		if old.Name != ks.Name || old.Host != ks.Host || old.Port != ks.Port ||
			old.LastUsed != ks.LastUsed || !sameStrings(old.LANAddrs, ks.LANAddrs) {
			*old = ks
			dirty = true
		}
	}
	if !found {
		c.cfg.Servers = append(c.cfg.Servers, ks)
		dirty = true
	}
	c.cfgMu.Unlock()
	if dirty {
		_ = c.SaveConfig()
	}
	if changed {
		c.resetRoute()
	}
	return changed
}

// KnownServers 连过的储存端，最近用的在前。
func (c *Client) KnownServers() []KnownServer {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	out := append([]KnownServer(nil), c.cfg.Servers...)
	for i := range out {
		out[i].LANAddrs = append([]string(nil), out[i].LANAddrs...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastUsed > out[j].LastUsed })
	return out
}

// UseServer 切到连过的某台储存端。host 非空时用它（发现到的新地址），否则用记下的地址。
func (c *Client) UseServer(ks KnownServer, host string, port int) error {
	if host == "" {
		host, port = ks.Host, ks.Port
	}
	if port == 0 {
		port = proto.DefaultAPIPort
	}
	if c.session != nil {
		return c.requireSessionEndpoint(host, port, ks.InstallID)
	}
	c.cfgMu.Lock()
	c.cfg.Host, c.cfg.Port = host, port
	c.cfg.InstallID = ks.InstallID
	c.cfg.LANAddrs = append([]string(nil), ks.LANAddrs...)
	c.cfgMu.Unlock()
	c.resetRoute()
	return c.SaveConfig()
}

// ForgetServer 从列表里去掉一台（不能去掉当前这台）。
func (c *Client) ForgetServer(installID string) {
	c.cfgMu.Lock()
	if installID == "" || installID == c.cfg.InstallID {
		c.cfgMu.Unlock()
		return
	}
	kept := c.cfg.Servers[:0]
	for _, s := range c.cfg.Servers {
		if s.InstallID != installID {
			kept = append(kept, s)
		}
	}
	c.cfg.Servers = kept
	c.cfgMu.Unlock()
	_ = c.SaveConfig()
}

// resetRoute 换了储存端：上一台的局域网线路和测速结果全部作废。
func (c *Client) resetRoute() {
	c.route.mu.Lock()
	c.route.host = ""
	c.route.checkedAt = time.Time{}
	c.route.measuredAt = time.Time{}
	c.route.lastAdv = ""
	c.route.mu.Unlock()
	c.transport.CloseIdleConnections()
}
