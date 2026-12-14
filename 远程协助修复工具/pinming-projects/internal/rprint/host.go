package rprint

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 协议头。
const (
	HeaderKey    = "X-XTPrint-Key"
	HeaderDriver = "X-XTPrint-Driver"
	HeaderInf    = "X-XTPrint-Inf"
	HeaderEnv    = "X-XTPrint-Env"
)

// maxJobBytes 单份打印数据上限（解压后）。正常文档几 MB 到几百 MB。
const maxJobBytes = 4 << 30

// HostInfo GET /v1/info 的返回。没口令或口令不对时 Printers 为空、Authorized=false。
type HostInfo struct {
	Paid       bool          `json:"paid,omitempty"`
	Name       string        `json:"name"`
	Version    string        `json:"version"`
	NeedKey    bool          `json:"needKey"`
	Authorized bool          `json:"authorized"`
	Addrs      []string      `json:"addrs"`
	Printers   []PrinterInfo `json:"printers"`
	PDF        bool          `json:"pdf,omitempty"` // 支持 /v1/print-pdf（Mac 等没有驱动的使用端用）
}

// PrintResult POST /v1/print 的返回。
type PrintResult struct {
	OK    bool   `json:"ok"`
	Job   int    `json:"job"`
	Error string `json:"error,omitempty"`
}

// Host 共享端：把本机选中的打印机开放给 ZeroTier/局域网里的使用端。
type Host struct {
	Billing PaidBilling // 测试注入；生产从本机加密会话读取
	Spool   Spooler
	Log     *JobLog
	Name    string
	Version string
	Addrs   func() []string // 本机对外地址（ZeroTier 优先）
	TempDir string
	PDF     PDFPrinter // 为 nil 时不支持 PDF 模式

	mu     sync.RWMutex
	cfg    ShareConfig
	srv    *http.Server
	active atomic.Int32
}

// SetConfig 换设置（口令、共享哪几台）。端口变化由调用方重启 Host。
func (h *Host) SetConfig(c ShareConfig) {
	h.mu.Lock()
	h.cfg = c
	h.mu.Unlock()
}

func (h *Host) config() ShareConfig {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg
}

// Busy 正在收或正在交给打印机的作业数。自动更新要等它为 0。
func (h *Host) Busy() int { return int(h.active.Load()) }

// Handler HTTP 路由，测试直接用。
func (h *Host) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/info", h.handleInfo)
	mux.HandleFunc("/v1/paid-print", h.handlePaidPrint)
	mux.HandleFunc("/v1/print", h.handlePrint)
	mux.HandleFunc("/v1/print-pdf", h.handlePrintPDF)
	mux.HandleFunc("/v1/caps", h.handleCaps)
	mux.HandleFunc("/v1/driver", h.handleDriver)
	return h.guard(mux)
}

// Start 在所有网卡上监听。来源地址在 guard 里限定为内网。
func (h *Host) Start(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return fmt.Errorf("监听端口 %d 失败（可能被占用）: %w", port, err)
	}
	h.srv = &http.Server{
		Handler:           h.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() { _ = h.srv.Serve(ln) }()
	return nil
}

// Stop 停止监听；正在收的作业最多等 30 秒。
func (h *Host) Stop() {
	if h.srv == nil {
		return
	}
	ctxDone := make(chan struct{})
	go func() {
		_ = h.srv.Close()
		close(ctxDone)
	}()
	select {
	case <-ctxDone:
	case <-time.After(30 * time.Second):
	}
	h.srv = nil
}

// guard 只接受回环、私有网段、运营商级 NAT 段（部分 ZeroTier 网络用）的来源。
func (h *Host) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || !AllowedPeer(net.ParseIP(host)) {
			http.Error(w, "只接受 ZeroTier 或局域网内的连接", http.StatusForbidden)
			return
		}
		start := time.Now()
		next.ServeHTTP(w, r)
		if d := time.Since(start); d > 3*time.Second && !strings.HasPrefix(r.URL.Path, "/v1/print") && r.URL.Path != "/v1/driver" {
			log.Printf("请求 %s 来自 %s 用了 %.1f 秒", r.URL.Path, host, d.Seconds())
		}
	})
}

// AllowedPeer 来源是否在内网范围。
func AllowedPeer(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1]&0xC0 == 64 {
		return true // 100.64.0.0/10
	}
	return false
}

func (h *Host) authorized(r *http.Request) bool {
	key := h.config().Key
	if key == "" {
		return true
	}
	got := r.Header.Get(HeaderKey)
	return subtle.ConstantTimeCompare([]byte(got), []byte(key)) == 1
}

func (h *Host) handleInfo(w http.ResponseWriter, r *http.Request) {
	cfg := h.config()
	info := HostInfo{Paid: PaidEdition, Name: h.Name, Version: h.Version, NeedKey: cfg.Key != "", PDF: h.PDF != nil}
	if h.Addrs != nil {
		info.Addrs = h.Addrs()
	}
	if h.authorized(r) {
		info.Authorized = true
		all, err := h.Spool.Printers()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		info.Printers = []PrinterInfo{}
		for _, p := range all {
			if cfg.Shared(p.Name) {
				if PaidEdition {
					price, ok := cfg.Prices[p.Name]
					if !ok || price.ID == "" {
						continue
					}
					if h.PDF != nil {
						if caps := h.PDF.Caps(p.Name); caps != nil {
							price.Duplex = caps.Duplex
						}
					}
					p.Paid = &price
				}
				info.Printers = append(info.Printers, p)
			}
		}
	}
	writeJSON(w, http.StatusOK, info)
}

// sharedPrinter 校验口令和打印机，返回本机打印机信息。
func (h *Host) sharedPrinter(w http.ResponseWriter, r *http.Request) (*PrinterInfo, bool) {
	if !h.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, PrintResult{Error: "访问口令不对"})
		return nil, false
	}
	name := r.URL.Query().Get("printer")
	if !h.config().Shared(name) {
		writeJSON(w, http.StatusNotFound, PrintResult{Error: "共享端没有共享打印机「" + name + "」"})
		return nil, false
	}
	all, err := h.Spool.Printers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, PrintResult{Error: err.Error()})
		return nil, false
	}
	for i := range all {
		if strings.EqualFold(all[i].Name, name) {
			return &all[i], true
		}
	}
	writeJSON(w, http.StatusNotFound, PrintResult{Error: "共享端找不到打印机「" + name + "」，可能已被删除"})
	return nil, false
}

// incomingJob 正在收的一份作业：数据已完整落盘并通过 gzip 校验。
type incomingJob struct {
	p     *PrinterInfo
	f     *os.File
	doc   string
	peer  string
	rec   JobRecord
	start time.Time
}

// finishJob 记一条打印记录并回复使用端。err 为空表示成功。
func (h *Host) finishJob(w http.ResponseWriter, j *incomingJob, code int, err string, job int) {
	j.rec.Millis = time.Since(j.start).Milliseconds()
	if err != "" {
		j.rec.Error = err
		h.Log.Add(j.rec)
		writeJSON(w, code, PrintResult{Error: err})
		return
	}
	j.rec.OK = true
	h.Log.Add(j.rec)
	writeJSON(w, http.StatusOK, PrintResult{OK: true, Job: job})
}

// receiveJob 校验口令和打印机，把 gzip 压缩的请求体完整收到临时文件。
// 返回 nil 表示已经回复过错误。成功时调用方负责 cleanup。
func (h *Host) receiveJob(w http.ResponseWriter, r *http.Request, ext string) (*incomingJob, func()) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return nil, nil
	}
	p, ok := h.sharedPrinter(w, r)
	if !ok {
		return nil, nil
	}
	q := r.URL.Query()
	j := &incomingJob{p: p, doc: strings.TrimSpace(q.Get("doc")), peer: strings.TrimSpace(q.Get("from")), start: time.Now()}
	if j.doc == "" {
		j.doc = "远程打印"
	}
	if j.peer == "" {
		j.peer, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	j.rec = JobRecord{Dir: "in", Printer: p.Name, Doc: j.doc, Peer: j.peer}

	dir := h.TempDir
	if dir == "" {
		dir = filepath.Join(DataDir(), "spool")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		h.finishJob(w, j, http.StatusInternalServerError, err.Error(), 0)
		return nil, nil
	}
	f, err := os.CreateTemp(dir, "job-*"+ext)
	if err != nil {
		h.finishJob(w, j, http.StatusInternalServerError, err.Error(), 0)
		return nil, nil
	}
	j.f = f
	cleanup := func() {
		f.Close()
		os.Remove(f.Name())
	}

	wire := &countReader{r: r.Body}
	gz, err := gzip.NewReader(wire)
	if err != nil {
		cleanup()
		h.finishJob(w, j, http.StatusBadRequest, "打印数据不完整: "+err.Error(), 0)
		return nil, nil
	}
	limit := int64(maxJobBytes)
	if PaidEdition {
		limit = maxPaidBytes
	}
	n, err := io.Copy(f, io.LimitReader(gz, limit+1))
	if err != nil {
		cleanup()
		h.finishJob(w, j, http.StatusBadRequest, "打印数据传输中断: "+err.Error(), 0)
		return nil, nil
	}
	if n > limit {
		cleanup()
		message := "打印数据超过 4 GB"
		if PaidEdition {
			message = "收费打印数据超过 512 MB"
		}
		h.finishJob(w, j, http.StatusRequestEntityTooLarge, message, 0)
		return nil, nil
	}
	j.rec.Bytes, j.rec.Wire = n, wire.n
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		cleanup()
		h.finishJob(w, j, http.StatusInternalServerError, err.Error(), 0)
		return nil, nil
	}
	return j, cleanup
}

// handlePrint 收一份 gzip 压缩的打印数据。先完整落盘并通过 gzip 校验，
// 再整份交给打印机：连接中途断了就丢弃，不会打出半份。
func (h *Host) handlePrint(w http.ResponseWriter, r *http.Request) {
	if PaidEdition {
		writeJSON(w, http.StatusPaymentRequired, PrintResult{Error: "收费打印机必须登录并经过计费授权"})
		return
	}
	h.active.Add(1)
	defer h.active.Add(-1)
	j, cleanup := h.receiveJob(w, r, ".prn")
	if j == nil {
		return
	}
	defer cleanup()
	title := j.doc
	if j.peer != "" {
		title = j.doc + "（来自 " + j.peer + "）"
	}
	job, err := h.Spool.PrintRaw(j.p.Name, title, j.f)
	if err != nil {
		h.finishJob(w, j, http.StatusBadGateway, "交给打印机失败: "+err.Error(), 0)
		return
	}
	h.finishJob(w, j, 0, "", job)
}

// handlePrintPDF 收一份 gzip 压缩的 PDF，用本机驱动打印。选项见 PDFOptions。
func (h *Host) handlePrintPDF(w http.ResponseWriter, r *http.Request) {
	if PaidEdition {
		writeJSON(w, http.StatusPaymentRequired, PrintResult{Error: "请通过收费打印队列提交任务"})
		return
	}
	if h.PDF == nil {
		writeJSON(w, http.StatusNotImplemented, PrintResult{Error: "共享端不支持 PDF 打印，请把接打印机的电脑上的 XT远程打印 换成安装版并升级到最新版"})
		return
	}
	h.active.Add(1)
	defer h.active.Add(-1)
	j, cleanup := h.receiveJob(w, r, ".pdf")
	if j == nil {
		return
	}
	defer cleanup()
	head := make([]byte, 1024)
	n, _ := io.ReadFull(j.f, head)
	if !bytes.Contains(head[:n], []byte("%PDF-")) {
		h.finishJob(w, j, http.StatusUnsupportedMediaType, "收到的不是 PDF", 0)
		return
	}
	o := ParsePDFOptions(r.URL.Query())
	if o.Source != "" {
		var sources []string
		if c := h.PDF.Caps(j.p.Name); c != nil {
			sources = c.Sources
		}
		o.Source = ResolveSource(o.Source, sources)
	}
	_ = j.f.Close() // PDF 打印程序要自己打开这个文件
	title := j.doc
	if j.peer != "" {
		title = j.doc + "（来自 " + j.peer + "）"
	}
	if err := h.PDF.PrintPDF(j.p.Name, title, j.f.Name(), o); err != nil {
		h.finishJob(w, j, http.StatusBadGateway, "交给打印机失败: "+err.Error(), 0)
		return
	}
	h.finishJob(w, j, 0, "", 0)
}

// handleCaps 打印机在本机驱动里支持的双面、彩色、纸张、纸盒。
func (h *Host) handleCaps(w http.ResponseWriter, r *http.Request) {
	p, ok := h.sharedPrinter(w, r)
	if !ok {
		return
	}
	var c *PrinterCaps
	if h.PDF != nil {
		c = h.PDF.Caps(p.Name)
	}
	if c == nil {
		c = &PrinterCaps{}
	}
	if c.Media == nil {
		c.Media = []string{}
	}
	if c.Sources == nil {
		c.Sources = []string{}
	}
	writeJSON(w, http.StatusOK, c)
}

// handleDriver 把打印机驱动包打成 zip 发给使用端。系统自带驱动返回 204，使用端按名字装。
func (h *Host) handleDriver(w http.ResponseWriter, r *http.Request) {
	p, ok := h.sharedPrinter(w, r)
	if !ok {
		return
	}
	pkg, err := h.Spool.DriverPackage(p.Driver)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, PrintResult{Error: "读取驱动失败: " + err.Error()})
		return
	}
	w.Header().Set(HeaderDriver, pkg.Name)
	w.Header().Set(HeaderEnv, pkg.Env)
	if pkg.Inbox {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set(HeaderInf, pkg.Inf)
	w.Header().Set("Content-Type", "application/zip")
	zw := zip.NewWriter(w)
	err = filepath.WalkDir(pkg.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(pkg.Dir, path)
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		dst, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		// 头已经发出去了，只能断开；使用端解压时会发现 zip 不完整
		panic(http.ErrAbortHandler)
	}
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// ---------------------------------------------------------------------------
// 使用端调用共享端
// ---------------------------------------------------------------------------

// HostURL 拼共享端地址。
func HostURL(addr string, port int, path string) string {
	return "http://" + net.JoinHostPort(addr, strconv.Itoa(port)) + path
}

// FetchInfo 查共享端信息。
func FetchInfo(addr string, port int, key string, timeout time.Duration) (*HostInfo, error) {
	req, err := http.NewRequest(http.MethodGet, HostURL(addr, port, "/v1/info"), nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set(HeaderKey, key)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("共享端返回 HTTP %d", resp.StatusCode)
	}
	var info HostInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, errors.New("对方不是 XT远程打印 共享端")
	}
	return &info, nil
}

// FetchCaps 查共享端一台打印机的能力（双面、彩色、纸张、纸盒）。
func FetchCaps(addr string, port int, key, printer string, timeout time.Duration) (*PrinterCaps, error) {
	req, err := http.NewRequest(http.MethodGet, HostURL(addr, port, "/v1/caps?printer="+url.QueryEscape(printer)), nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set(HeaderKey, key)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var pr PrintResult
		if json.NewDecoder(resp.Body).Decode(&pr) == nil && pr.Error != "" {
			return nil, errors.New(pr.Error)
		}
		return nil, fmt.Errorf("共享端返回 HTTP %d", resp.StatusCode)
	}
	var c PrinterCaps
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		return nil, err
	}
	return &c, nil
}
