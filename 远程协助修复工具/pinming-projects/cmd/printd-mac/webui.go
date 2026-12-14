package main

// 设置网页：服务在 127.0.0.1:9641 上提供，只有本机能打开。
// 防别的网站借浏览器乱改设置：只认 Host 是 127.0.0.1/localhost 的请求，
// 改设置的请求必须带自定义头（跨站页面带不了，浏览器会先发预检，这里不答）。

import (
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/macprint"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/winsys"
)

//go:embed web/index.html
var indexHTML []byte

//go:embed web/icon.png
var iconPNG []byte

const uiHeader = "X-XTPrint-UI"

// DownloadPage 官网上 XT远程打印的页面，检查更新时打开。
const DownloadPage = "https://zero.kj1001.top/printer"

type webUI struct {
	rt *rprint.Runtime
	mu sync.Mutex // 改设置文件和本机打印队列时串行
}

func serveUI(rt *rprint.Runtime, stop <-chan struct{}) {
	ui := &webUI{rt: rt}
	srv := &http.Server{
		Addr:              "127.0.0.1:" + strconv.Itoa(uiPort),
		Handler:           ui.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-stop
		_ = srv.Close()
	}()
	for {
		err := srv.ListenAndServe()
		if err == http.ErrServerClosed {
			return
		}
		log.Printf("设置网页启动失败（端口 %d）: %v，30 秒后重试", uiPort, err)
		select {
		case <-stop:
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func (u *webUI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", u.handleIndex)
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(iconPNG)
	})
	mux.HandleFunc("/api/state", u.handleState)
	mux.HandleFunc("/api/ping", u.post(u.handlePing))
	mux.HandleFunc("/api/scan", u.post(u.handleScan))
	mux.HandleFunc("/api/add", u.post(u.handleAdd))
	mux.HandleFunc("/api/remove", u.post(u.handleRemove))
	mux.HandleFunc("/api/test", u.post(u.handleTest))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localHost(r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// localHost 只认本机地址，挡住 DNS 重绑定。
func localHost(host string) bool {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = host, ""
	}
	if port != "" && port != strconv.Itoa(uiPort) {
		return false
	}
	return h == "127.0.0.1" || strings.EqualFold(h, "localhost")
}

func (u *webUI) post(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get(uiHeader) != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		fn(w, r)
	}
}

func (u *webUI) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, msg string) { writeJSON(w, map[string]string{"error": msg}) }

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10)).Decode(v)
}

func ipList(list []winsys.ZTAddr) []string {
	out := []string{}
	for _, a := range list {
		out = append(out, a.IP.String())
	}
	return out
}

type remoteView struct {
	ID        string   `json:"id"`
	LocalName string   `json:"localName"`
	Queue     string   `json:"queue"`
	HostName  string   `json:"hostName"`
	Printer   string   `json:"printer"`
	Addrs     []string `json:"addrs"`
	QueueOK   bool     `json:"queueOK"`
	NeedKey   bool     `json:"needKey"`
}

func (u *webUI) handleState(w http.ResponseWriter, r *http.Request) {
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		writeErr(w, "读设置失败: "+err.Error())
		return
	}
	remotes := []remoteView{}
	for _, x := range cfg.Remotes {
		remotes = append(remotes, remoteView{ID: x.ID, LocalName: x.LocalName, Queue: x.QueueName(), HostName: x.HostName,
			Printer: x.Printer, Addrs: x.Addrs, QueueOK: macprint.QueueExists(x.QueueName()), NeedKey: x.Key != ""})
	}
	jobs := rprint.RecentJobs(rprint.JobLogPath(), 30)
	if jobs == nil {
		jobs = []rprint.JobRecord{}
	}
	writeJSON(w, map[string]any{
		"version":     AppVersion,
		"machine":     u.rt.Name,
		"ztAddrs":     ipList(winsys.ZeroTierAddrs()),
		"lanAddrs":    ipList(winsys.LANAddrs()),
		"ztInstalled": winsys.ZeroTierInstalled() || len(winsys.ZeroTierAddrs()) > 0,
		"remotes":     remotes,
		"jobs":        jobs,
		"download":    DownloadPage,
	})
}

func (u *webUI) findRemote(id string) (*rprint.Remote, error) {
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return nil, err
	}
	_, r := cfg.FindRemote(id)
	if r == nil {
		return nil, errors.New("找不到这台远程打印机，请刷新页面")
	}
	return r, nil
}

// handlePing 看一台远程打印机现在能不能连上，经哪个地址、多快、打印机状态。
func (u *webUI) handlePing(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if readJSON(r, &req) != nil {
		writeErr(w, "请求不对")
		return
	}
	rm, err := u.findRemote(req.ID)
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	for _, a := range rm.Addrs {
		start := time.Now()
		info, err := rprint.FetchInfo(a, rm.Port, rm.Key, 4*time.Second)
		if err != nil {
			continue
		}
		res := map[string]any{"online": true, "via": a, "latency": time.Since(start).Milliseconds(),
			"authorized": info.Authorized, "pdf": info.PDF}
		for _, p := range info.Printers {
			if strings.EqualFold(p.Name, rm.Printer) {
				res["status"], res["printerOnline"] = p.Status, p.Online
			}
		}
		if _, ok := res["status"]; !ok {
			res["status"] = "对方没有共享这台打印机了"
		}
		writeJSON(w, res)
		return
	}
	writeJSON(w, map[string]any{"online": false})
}

func (u *webUI) handleScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string `json:"key"`
		Extra string `json:"extra"`
	}
	if readJSON(r, &req) != nil {
		writeErr(w, "请求不对")
		return
	}
	var extra []string
	for _, s := range strings.Fields(strings.NewReplacer(",", " ", "，", " ", "、", " ").Replace(req.Extra)) {
		if ip := net.ParseIP(s); ip != nil && ip.To4() != nil {
			extra = append(extra, ip.String())
		}
	}
	found := rprint.Scan(rprint.DefaultPort, strings.TrimSpace(req.Key), extra)
	if found == nil {
		found = []rprint.FoundHost{}
	}
	writeJSON(w, map[string]any{"hosts": found})
}

// handleAdd 添加远程打印机：问共享端、生成 PPD、加本机打印队列、写设置（服务 2 秒内开始转发）。
func (u *webUI) handleAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Addr    string `json:"addr"`
		Key     string `json:"key"`
		Printer string `json:"printer"`
		Name    string `json:"name"`
	}
	if readJSON(r, &req) != nil || net.ParseIP(req.Addr) == nil || req.Printer == "" {
		writeErr(w, "请求不对")
		return
	}
	req.Key = strings.TrimSpace(req.Key)
	info, err := rprint.FetchInfo(req.Addr, rprint.DefaultPort, req.Key, 8*time.Second)
	if err != nil {
		writeErr(w, "连不上对方电脑："+err.Error())
		return
	}
	if !info.Authorized {
		writeErr(w, "访问口令不对")
		return
	}
	if !info.PDF {
		writeErr(w, "对方电脑上的 XT远程打印 版本太旧，不支持 Mac 打印。请在对方电脑上安装最新的安装版后再添加。")
		return
	}
	var printer *rprint.PrinterInfo
	for i := range info.Printers {
		if info.Printers[i].Name == req.Printer {
			printer = &info.Printers[i]
		}
	}
	if printer == nil {
		writeErr(w, "对方没有共享打印机「"+req.Printer+"」")
		return
	}
	caps, err := rprint.FetchCaps(req.Addr, rprint.DefaultPort, req.Key, req.Printer, 15*time.Second)
	if err != nil {
		log.Printf("读打印机能力失败（用常见选项）: %v", err)
		caps = nil
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		writeErr(w, "读设置失败: "+err.Error())
		return
	}
	for _, x := range cfg.Remotes {
		if x.HostName == info.Name && x.Printer == req.Printer {
			writeErr(w, "这台打印机已经添加过了（本机名字「"+x.LocalName+"」）")
			return
		}
	}
	port, err := cfg.FreeLocalPort()
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	queue := macprint.QueueName(req.Printer, func(q string) bool {
		for _, x := range cfg.Remotes {
			if x.Queue == q {
				return true
			}
		}
		return macprint.QueueExists(q)
	})
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = req.Printer
	}
	addrs := []string{req.Addr}
	for _, a := range info.Addrs {
		if a != req.Addr {
			addrs = append(addrs, a)
		}
	}
	if err := macprint.AddQueue(queue, name, macprint.Location(info.Name), port, macprint.BuildPPD(req.Printer, caps)); err != nil {
		writeErr(w, err.Error())
		return
	}
	cfg.Remotes = append(cfg.Remotes, rprint.Remote{
		ID: rprint.NewID(), HostName: info.Name, Addrs: addrs, Port: rprint.DefaultPort, Key: req.Key,
		Printer: req.Printer, Driver: printer.Driver, LocalName: name, LocalPort: port,
		AddedAt: time.Now().Format("2006-01-02 15:04"), Mode: rprint.ModePDF, Queue: queue,
	})
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		_ = macprint.RemoveQueue(queue)
		writeErr(w, "保存设置失败: "+err.Error())
		return
	}
	log.Printf("已添加远程打印机「%s」→ %s「%s」（队列 %s，本机端口 %d）", name, info.Name, req.Printer, queue, port)
	writeJSON(w, map[string]any{"ok": true, "name": name})
}

func (u *webUI) handleRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if readJSON(r, &req) != nil {
		writeErr(w, "请求不对")
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		writeErr(w, "读设置失败: "+err.Error())
		return
	}
	i, rm := cfg.FindRemote(req.ID)
	if rm == nil {
		writeErr(w, "找不到这台远程打印机，请刷新页面")
		return
	}
	if err := macprint.RemoveQueue(rm.QueueName()); err != nil {
		writeErr(w, err.Error())
		return
	}
	cfg.Remotes = append(cfg.Remotes[:i], cfg.Remotes[i+1:]...)
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		writeErr(w, "保存设置失败: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (u *webUI) handleTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if readJSON(r, &req) != nil {
		writeErr(w, "请求不对")
		return
	}
	rm, err := u.findRemote(req.ID)
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	if err := macprint.PrintTestPage(rm.QueueName(), u.rt.Name); err != nil {
		writeErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
