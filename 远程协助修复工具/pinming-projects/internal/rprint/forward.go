package rprint

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// 连接共享端的超时：每个地址试一次，ZeroTier 刚唤醒时第一个包可能慢。
const dialTimeout = 4 * time.Second

// 等后台打印送数据的空闲超时：超过这么久一个字节都没来就当它卡住了。
const spoolIdleTimeout = 2 * time.Minute

// Forwarder 使用端一台远程打印机的转发器：监听 127.0.0.1:LocalPort，
// 本机后台打印把数据送进来，压缩后转给共享端。
type Forwarder struct {
	Billing     PaidBilling
	JobIdentity func(string) string
	R           Remote
	Spool       Spooler // 取作业名用，可为 nil
	Log         *JobLog
	From        string // 本机电脑名，共享端队列里显示「来自谁」
	// Options PDF 模式取本机正在送出的作业的打印选项，可为 nil（按共享端打印机默认打）。
	Options func(queue string) (PDFOptions, bool)

	mu       sync.Mutex
	ln       net.Listener
	lastGood string
	closed   bool
}

// Start 开始监听。
func (f *Forwarder) Start() error {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(f.R.LocalPort)))
	if err != nil {
		return fmt.Errorf("本机端口 %d 被占用: %w", f.R.LocalPort, err)
	}
	f.mu.Lock()
	f.ln = ln
	f.mu.Unlock()
	go f.serve(ln)
	return nil
}

// Stop 停止监听，进行中的作业继续传完。
func (f *Forwarder) Stop() {
	f.mu.Lock()
	f.closed = true
	ln := f.ln
	f.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
}

func (f *Forwarder) serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			f.mu.Lock()
			closed := f.closed
			f.mu.Unlock()
			if closed {
				return
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		go f.handle(c)
	}
}

// addrOrder 上次成功的地址排最前。
func (f *Forwarder) addrOrder() []string {
	f.mu.Lock()
	last := f.lastGood
	f.mu.Unlock()
	out := make([]string, 0, len(f.R.Addrs)+1)
	if last != "" {
		out = append(out, last)
	}
	for _, a := range f.R.Addrs {
		if a != last {
			out = append(out, a)
		}
	}
	return out
}

// dialHost 按顺序连共享端，返回连上的连接和地址。
func (f *Forwarder) dialHost() (net.Conn, string, error) {
	var lastErr error = errors.New("没有共享端地址")
	for _, a := range f.addrOrder() {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(a, strconv.Itoa(f.R.Port)), dialTimeout)
		if err == nil {
			f.mu.Lock()
			f.lastGood = a
			f.mu.Unlock()
			return c, a, nil
		}
		lastErr = err
	}
	return nil, "", lastErr
}

// abort 用 RST 断开本机后台打印的连接：它会把作业留在队列里，过一会儿自动重试。
func abort(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}
	_ = c.Close()
}

func (f *Forwarder) handle(local net.Conn) {
	if PaidEdition {
		f.handlePaid(local)
		return
	}
	start := time.Now()
	rec := JobRecord{Dir: "out", Printer: f.R.LocalName, Peer: f.R.HostName}
	if f.Spool != nil {
		rec.Doc, _ = f.Spool.CurrentDoc(f.R.QueueName())
	}
	var opts PDFOptions
	if f.R.Mode == ModePDF && f.Options != nil {
		opts, _ = f.Options(f.R.QueueName())
	}
	finish := func(err error) {
		rec.Millis = time.Since(start).Milliseconds()
		if err != nil {
			rec.Error = err.Error()
		} else {
			rec.OK = true
		}
		if rec.Bytes > 0 || err != nil {
			f.Log.Add(rec)
		}
	}

	// 先连共享端，连不上就不收数据，作业原样留在本机队列里
	hostConn, addr, err := f.dialHost()
	if err != nil {
		abort(local)
		log.Printf("远程打印 %s: 连不上共享端 %s: %v", f.R.LocalName, f.R.HostName, err)
		finish(fmt.Errorf("连不上共享端「%s」，作业留在本机队列，稍后自动重试", f.R.HostName))
		return
	}

	// 后台打印偶尔只连一下不发数据（探测端口），这种不转发
	br := bufio.NewReaderSize(&idleReader{c: local}, 256*1024)
	if _, err := br.Peek(1); err != nil {
		_ = hostConn.Close()
		_ = local.Close()
		return
	}

	res, err := f.post(hostConn, addr, rec.Doc, opts, br, &rec)
	if err != nil {
		abort(local)
		log.Printf("远程打印 %s: %v", f.R.LocalName, err)
		finish(err)
		return
	}
	_ = local.Close()
	if !res.OK {
		finish(errors.New(res.Error))
		return
	}
	finish(nil)
}

// post 把本机数据边读边压缩发给共享端，等共享端确认已交给打印机。
// PDF 模式发到 /v1/print-pdf 并带上打印选项，其余发到 /v1/print。
func (f *Forwarder) post(conn net.Conn, addr, doc string, opts PDFOptions, src io.Reader, rec *JobRecord) (*PrintResult, error) {
	used := false
	tr := &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			if used {
				return nil, errors.New("连接已用过")
			}
			used = true
			return conn, nil
		},
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()

	pr, pw := io.Pipe()
	wire := &countWriter{w: pw}
	done := make(chan struct{})
	go func() {
		defer close(done)
		gz, _ := gzip.NewWriterLevel(wire, gzip.DefaultCompression)
		n, err := io.Copy(gz, src)
		rec.Bytes = n
		if err == nil {
			err = gz.Close()
		}
		pw.CloseWithError(err)
	}()

	path, ctype := "/v1/print", "application/octet-stream"
	q := url.Values{}
	if f.R.Mode == ModePDF {
		path, ctype = "/v1/print-pdf", "application/pdf"
		q = opts.Values()
	}
	q.Set("printer", f.R.Printer)
	q.Set("doc", doc)
	q.Set("from", f.From)
	req, err := http.NewRequest(http.MethodPost, HostURL(addr, f.R.Port, path+"?"+q.Encode()), pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", ctype)
	if f.R.Key != "" {
		req.Header.Set(HeaderKey, f.R.Key)
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		_ = pr.CloseWithError(err)
		<-done
		rec.Wire = wire.n
		return nil, fmt.Errorf("传给共享端「%s」中断: %w", f.R.HostName, err)
	}
	defer resp.Body.Close()
	_ = pr.CloseWithError(errors.New("共享端已回复"))
	<-done
	rec.Wire = wire.n
	var res PrintResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("共享端返回 HTTP %d", resp.StatusCode)
	}
	if !res.OK && res.Error == "" {
		res.Error = fmt.Sprintf("共享端返回 HTTP %d", resp.StatusCode)
	}
	return &res, nil
}

// idleReader 每次读之前刷新超时，后台打印卡住不发数据时不会永远挂着。
type idleReader struct{ c net.Conn }

func (r *idleReader) Read(p []byte) (int, error) {
	_ = r.c.SetReadDeadline(time.Now().Add(spoolIdleTimeout))
	return r.c.Read(p)
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
