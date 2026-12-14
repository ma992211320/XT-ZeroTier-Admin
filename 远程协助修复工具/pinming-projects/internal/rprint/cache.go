package rprint

import (
	"sync"
	"time"
)

// cachedSpool 打印机列表缓存。Windows 读打印机详细状态（EnumPrinters 第 2 级）会逐台去问，
// 有网络打印机、传真、脱机打印机时一次要十几秒；共享端每个请求都现查会让对方超时。
// 这里后台刷新、请求直接拿上一次的结果，只有第一次没有结果时才等。
type cachedSpool struct {
	Spooler
	ttl time.Duration

	mu         sync.Mutex
	list       []PrinterInfo
	err        error
	at         time.Time
	refreshing bool
	ready      chan struct{} // 第一次刷新完成后关闭
}

// Cached 给 Spooler 套一层打印机列表缓存，其余方法原样转发。
func Cached(sp Spooler, ttl time.Duration) Spooler {
	if c, ok := sp.(*cachedSpool); ok {
		return c
	}
	return &cachedSpool{Spooler: sp, ttl: ttl, ready: make(chan struct{})}
}

// firstWait 第一次读列表最多等这么久，超时就先返回空列表。
const firstWait = 25 * time.Second

func (c *cachedSpool) Printers() ([]PrinterInfo, error) {
	c.mu.Lock()
	if !c.refreshing && (c.at.IsZero() || time.Since(c.at) > c.ttl) {
		c.refreshing = true
		go c.refresh()
	}
	ready := c.ready
	c.mu.Unlock()

	select {
	case <-ready:
	case <-time.After(firstWait):
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]PrinterInfo, len(c.list))
	copy(out, c.list)
	if c.at.IsZero() && c.err == nil {
		return out, nil
	}
	return out, c.err
}

// Refresh 立即重读（比如刚改了共享设置），不等结果。
func (c *cachedSpool) Refresh() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.refreshing {
		c.refreshing = true
		go c.refresh()
	}
}

func (c *cachedSpool) refresh() {
	list, err := c.Spooler.Printers()
	c.mu.Lock()
	defer c.mu.Unlock()
	first := c.at.IsZero()
	if err == nil || first {
		c.list, c.err = list, err
	}
	c.at = time.Now()
	c.refreshing = false
	if first {
		close(c.ready)
	}
}
