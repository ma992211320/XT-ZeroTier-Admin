package main

// 设置网页：服务在 127.0.0.1:9641 上提供，只有本机能打开。
// 防别的网站借浏览器乱改设置：只认 Host 是 127.0.0.1/localhost 的请求，
// 改设置的请求必须带自定义头（跨站页面带不了，浏览器会先发预检，这里不答）。

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/printsvc"
	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
)

//go:embed web/index.html
var indexHTML []byte

//go:embed web/icon.png
var iconPNG []byte

const uiHeader = "X-XTPrint-UI"

type webUI struct {
	rt *rprint.Runtime
	mu sync.Mutex

	updMu  sync.Mutex
	updMsg string
}

// serveUI 在服务里跑设置网页，stop 关闭时退出。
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

func uiAlive() bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(uiPort), time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (u *webUI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", u.handleIndex)
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(iconPNG)
	})
	mux.HandleFunc("/api/state", u.handleState)
	mux.HandleFunc("/api/share", u.post(u.handleShare))
	mux.HandleFunc("/api/check-update", u.post(u.handleCheckUpdate))
	mux.HandleFunc("/api/update", u.post(u.handleUpdate))
	mux.HandleFunc("/api/zt", u.handleZT)
	mux.HandleFunc("/api/zt-setup", u.post(u.handleZTSetup))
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
	w.Header().Set("X-UA-Compatible", "IE=edge")
	_, _ = w.Write(indexHTML)
}

type uiState struct {
	Version  string               `json:"version"`
	Machine  string               `json:"machine"`
	ZTAddrs  []string             `json:"ztAddrs"`
	LANAddrs []string             `json:"lanAddrs"`
	Share    rprint.ShareConfig   `json:"share"`
	Printers []rprint.PrinterInfo `json:"printers"`
	Jobs     []rprint.JobRecord   `json:"jobs"`
	DataDir  string               `json:"dataDir"`
	Update   string               `json:"update"`
	Error    string               `json:"error"`
}

func ipList(list []winsys.ZTAddr) []string {
	out := []string{}
	for _, a := range list {
		out = append(out, a.IP.String())
	}
	return out
}

func (u *webUI) handleState(w http.ResponseWriter, r *http.Request) {
	st := uiState{
		Version:  AppVersion,
		Machine:  printsvc.Hostname(),
		ZTAddrs:  ipList(winsys.ZeroTierAddrs()),
		LANAddrs: ipList(winsys.LANAddrs()),
		Printers: []rprint.PrinterInfo{},
		DataDir:  dataDir(),
	}
	u.updMu.Lock()
	st.Update = u.updMsg
	u.updMu.Unlock()
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		st.Error = "读设置失败: " + err.Error()
	} else {
		st.Share = cfg.Share
	}
	all, err := u.rt.Spool.Printers()
	if err != nil {
		st.Error = err.Error()
	}
	for _, p := range all {
		if !rprint.IsForwardPort(p.Port) {
			st.Printers = append(st.Printers, p)
		}
	}
	st.Jobs = rprint.RecentJobs(rprint.JobLogPath(), 50)
	writeJSON(w, st)
}

func (u *webUI) handleShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled  bool     `json:"enabled"`
		Printers []string `json:"printers"`
		Key      string   `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeJSON(w, map[string]string{"error": "请求格式不对"})
		return
	}
	writeJSON(w, map[string]string{"error": u.saveShare(req.Enabled, req.Printers, req.Key)})
}

func (u *webUI) saveShare(enabled bool, printers []string, key string) string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if enabled && len(printers) == 0 {
		return "请至少勾选一台要共享的打印机"
	}
	cfg, err := rprint.LoadConfig(rprint.ConfigPath())
	if err != nil {
		return "读设置失败: " + err.Error()
	}
	cfg.Share.Enabled = enabled
	cfg.Share.Printers = printers
	cfg.Share.Key = strings.TrimSpace(key)
	if enabled {
		if err := ensureFirewall(cfg.Share.Port); err != nil {
			return err.Error()
		}
	} else {
		removeFirewall()
	}
	if err := rprint.SaveConfig(rprint.ConfigPath(), cfg); err != nil {
		return "保存失败: " + err.Error()
	}
	return ""
}

func (u *webUI) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{"current": AppVersion}
	info, err := update.Check("", update.ChannelPrinter, update.EditionSetup, AppVersion, 10*time.Second)
	switch {
	case update.DetectEdition() != update.EditionSetup:
		res["error"] = "这份程序不是用安装包装的，请到下载中心下载安装包覆盖安装"
	case err != nil:
		res["error"] = err.Error()
	case info != nil:
		res["available"] = true
		res["version"] = info.Version
	}
	writeJSON(w, res)
}

// handleUpdate 后台下载安装，服务会被安装包重启，页面过一会儿刷新即可。
func (u *webUI) handleUpdate(w http.ResponseWriter, r *http.Request) {
	u.setUpd("正在下载新版本…")
	go func() {
		ver, err := printsvc.TryUpdate(spec(), u.rt, true)
		switch {
		case err != nil:
			u.setUpd("更新失败：" + err.Error())
		case ver == "":
			u.setUpd("已是最新版本")
		default:
			u.setUpd(fmt.Sprintf("正在安装 %s，服务马上重启，约 1 分钟后刷新页面", ver))
		}
	}()
	writeJSON(w, map[string]string{"error": ""})
}

func (u *webUI) handleZT(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, printsvc.ZTState(r.URL.Query().Get("nwid")))
}

func (u *webUI) handleZTSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NWID string `json:"nwid"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req)
	msg := ""
	if err := printsvc.StartZTSetup(req.NWID); err != nil {
		msg = err.Error()
	}
	writeJSON(w, map[string]string{"error": msg})
}

func (u *webUI) setUpd(msg string) {
	u.updMu.Lock()
	u.updMsg = msg
	u.updMu.Unlock()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
