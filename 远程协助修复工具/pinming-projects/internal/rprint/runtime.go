package rprint

import (
	"log"
	"os"
	"sync"
	"time"
)

// Runtime 服务里常驻的部分：按设置文件起共享端和各台远程打印机的转发器。
// 设置界面只改设置文件，这里每 2 秒看一次有没有变化。
type Runtime struct {
	CfgPath string
	Spool   Spooler
	Log     *JobLog
	Name    string
	Version string
	PDF     PDFPrinter // 共享端打印 PDF，为 nil 时不支持 PDF 模式
	// JobOptions PDF 模式的使用端取本机正在送出的作业的打印选项（Mac 上问 CUPS），可为 nil。
	JobOptions func(queue string) (PDFOptions, bool)

	mu       sync.Mutex
	host     *Host
	hostPort int
	fwds     map[string]*Forwarder
	fwdKeys  map[string]Remote
	mtime    time.Time
	stop     chan struct{}
}

// Start 读设置并开始监视。
func (rt *Runtime) Start() {
	rt.stop = make(chan struct{})
	rt.Spool = Cached(rt.Spool, 10*time.Second)
	_, _ = rt.Spool.Printers() // 服务一起来就先读一遍，第一个请求不用等
	rt.fwds = map[string]*Forwarder{}
	rt.fwdKeys = map[string]Remote{}
	rt.reload(true)
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-rt.stop:
				return
			case <-t.C:
				rt.reload(false)
			}
		}
	}()
}

// Stop 停共享端和全部转发器。
func (rt *Runtime) Stop() {
	close(rt.stop)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.host != nil {
		rt.host.Stop()
		rt.host = nil
	}
	for id, f := range rt.fwds {
		f.Stop()
		delete(rt.fwds, id)
	}
}

// Busy 正在收的作业数，自动更新等它为 0。
func (rt *Runtime) Busy() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.host == nil {
		return 0
	}
	return rt.host.Busy()
}

func (rt *Runtime) reload(force bool) {
	st, err := os.Stat(rt.CfgPath)
	var mt time.Time
	if err == nil {
		mt = st.ModTime()
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !force && mt.Equal(rt.mtime) {
		return
	}
	cfg, err := LoadConfig(rt.CfgPath)
	if err != nil {
		log.Printf("读设置失败: %v", err)
		return
	}
	rt.mtime = mt
	rt.applyShare(cfg.Share)
	rt.applyRemotes(cfg.Remotes)
}

func (rt *Runtime) applyShare(s ShareConfig) {
	if !s.Enabled {
		if rt.host != nil {
			rt.host.Stop()
			rt.host = nil
			log.Printf("共享已关闭")
		}
		return
	}
	// 收费版共享出去的打印机不能再走 Windows 共享，否则别人绕过计费直接打
	if PaidEdition {
		for _, name := range s.Printers {
			if off, err := DisableWindowsShare(name); err != nil {
				log.Printf("「%s」%v", name, err)
			} else if off {
				log.Printf("「%s」已关闭 Windows 共享，改由收费共享提供", name)
			}
		}
	}
	if rt.host != nil && rt.hostPort != s.Port {
		rt.host.Stop()
		rt.host = nil
	}
	if rt.host == nil {
		h := &Host{Spool: rt.Spool, Log: rt.Log, Name: rt.Name, Version: rt.Version, Addrs: LocalAddrs, PDF: rt.PDF}
		h.SetConfig(s)
		if err := h.Start(s.Port); err != nil {
			log.Printf("共享端启动失败: %v", err)
			return
		}
		rt.host, rt.hostPort = h, s.Port
		log.Printf("共享端已在端口 %d 监听，共享 %v", s.Port, s.Printers)
		return
	}
	rt.host.SetConfig(s)
}

func (rt *Runtime) applyRemotes(list []Remote) {
	want := map[string]Remote{}
	for _, r := range list {
		want[r.ID] = r
	}
	for id, f := range rt.fwds {
		r, ok := want[id]
		if ok && sameRemote(r, rt.fwdKeys[id]) {
			continue
		}
		f.Stop()
		delete(rt.fwds, id)
		delete(rt.fwdKeys, id)
	}
	for id, r := range want {
		if _, ok := rt.fwds[id]; ok {
			continue
		}
		f := &Forwarder{R: r, Spool: rt.Spool, Log: rt.Log, From: rt.Name, Options: rt.JobOptions}
		if err := f.Start(); err != nil {
			log.Printf("远程打印机「%s」转发启动失败: %v", r.LocalName, err)
			continue
		}
		rt.fwds[id] = f
		rt.fwdKeys[id] = r
		log.Printf("远程打印机「%s」→ %s「%s」已就绪（本机端口 %d）", r.LocalName, r.HostName, r.Printer, r.LocalPort)
	}
}

func sameRemote(a, b Remote) bool {
	if a.Port != b.Port || a.Key != b.Key || a.Printer != b.Printer || a.LocalPort != b.LocalPort ||
		a.PaidSides != b.PaidSides || !samePaid(a.Paid, b.Paid) || a.LocalName != b.LocalName || a.HostName != b.HostName || a.Mode != b.Mode || a.Queue != b.Queue ||
		len(a.Addrs) != len(b.Addrs) {
		return false
	}
	for i := range a.Addrs {
		if a.Addrs[i] != b.Addrs[i] {
			return false
		}
	}
	return true
}
