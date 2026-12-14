package rprint

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSpool struct {
	mu   sync.Mutex
	jobs map[string][][]byte
	docs []string
}

func (f *fakeSpool) Printers() ([]PrinterInfo, error) {
	return []PrinterInfo{
		{Name: "HP1020", Driver: "HP LaserJet 1020", Status: "就绪", Online: true},
		{Name: "私人打印机", Driver: "Canon", Status: "就绪", Online: true},
	}, nil
}

func (f *fakeSpool) PrintRaw(printer, doc string, data io.Reader) (int, error) {
	b, err := io.ReadAll(data)
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.jobs == nil {
		f.jobs = map[string][][]byte{}
	}
	f.jobs[printer] = append(f.jobs[printer], b)
	f.docs = append(f.docs, doc)
	return len(f.docs), nil
}

func (f *fakeSpool) DriverPackage(driver string) (*DriverPkg, error) {
	return &DriverPkg{Name: driver, Inbox: true}, nil
}

func (f *fakeSpool) CurrentDoc(string) (string, string) { return "报价单.docx", "张三" }

func (f *fakeSpool) count(printer string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.jobs[printer])
}

func newHost(t *testing.T, key string) (*Host, *fakeSpool, string, int) {
	t.Helper()
	sp := &fakeSpool{}
	h := &Host{Spool: sp, Log: NewJobLog(filepath.Join(t.TempDir(), "jobs.log")), Name: "打印机电脑", Version: "test",
		TempDir: t.TempDir(), Addrs: func() []string { return []string{"127.0.0.1"} }}
	h.SetConfig(ShareConfig{Enabled: true, Key: key, Printers: []string{"HP1020"}})
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	return h, sp, host, p
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等待超时")
}

func TestForwardEndToEnd(t *testing.T) {
	_, sp, addr, port := newHost(t, "abc")
	logPath := filepath.Join(t.TempDir(), "out.log")
	fw := &Forwarder{
		R:     Remote{HostName: "打印机电脑", Addrs: []string{"127.0.0.2", addr}, Port: port, Key: "abc", Printer: "HP1020", LocalName: "HP1020（办公室）", LocalPort: freePort(t)},
		Spool: &fakeSpool{}, Log: NewJobLog(logPath), From: "外面的电脑",
	}
	if err := fw.Start(); err != nil {
		t.Fatal(err)
	}
	defer fw.Stop()

	// 模拟后台打印：连本机端口、写一份 PCL、关闭
	data := append(bytes.Repeat([]byte("\x1bE PCL page data "), 50000), make([]byte, 1000)...)
	_, _ = rand.Read(data[len(data)-1000:])
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(fw.R.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(data); err != nil {
		t.Fatal(err)
	}
	_ = c.(*net.TCPConn).CloseWrite()
	_, _ = io.ReadAll(c)
	c.Close()

	waitFor(t, func() bool { return sp.count("HP1020") == 1 })
	if !bytes.Equal(sp.jobs["HP1020"][0], data) {
		t.Fatal("共享端收到的数据和发出的不一致")
	}
	if !strings.Contains(sp.docs[0], "报价单.docx") || !strings.Contains(sp.docs[0], "外面的电脑") {
		t.Fatalf("作业名不对: %s", sp.docs[0])
	}
	waitFor(t, func() bool { return len(RecentJobs(logPath, 5)) == 1 })
	rec := RecentJobs(logPath, 5)[0]
	if !rec.OK || rec.Bytes != int64(len(data)) || rec.Wire >= rec.Bytes/5 {
		t.Fatalf("记录不对: %+v", rec)
	}
}

func TestForwardHostDownResetsSpooler(t *testing.T) {
	fw := &Forwarder{
		R:   Remote{HostName: "关机的电脑", Addrs: []string{"127.0.0.1"}, Port: freePort(t), LocalName: "x", LocalPort: freePort(t)},
		Log: NewJobLog(""),
	}
	if err := fw.Start(); err != nil {
		t.Fatal(err)
	}
	defer fw.Stop()
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(fw.R.LocalPort))
	if err != nil {
		// 单核时转发器断得比 Dial 返回还快，连接直接被重置，同样是期望的结果
		if strings.Contains(err.Error(), "reset") {
			return
		}
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	// 共享端连不上时转发器直接断开，后台打印会把作业留在队列重试
	buf := make([]byte, 10)
	if _, err := c.Read(buf); err == nil {
		t.Fatal("应该被断开")
	}
}

func TestHostRejectsTruncatedJob(t *testing.T) {
	_, sp, addr, port := newHost(t, "")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write(bytes.Repeat([]byte("data"), 10000))
	_ = gz.Close()
	cut := buf.Bytes()[:buf.Len()-6]
	resp, err := http.Post(HostURL(addr, port, "/v1/print?printer=HP1020"), "application/octet-stream", bytes.NewReader(cut))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || sp.count("HP1020") != 0 {
		t.Fatalf("残缺数据不应该打印: %d %d", resp.StatusCode, sp.count("HP1020"))
	}
}

func TestHostKeyAndSharedList(t *testing.T) {
	_, sp, addr, port := newHost(t, "secret")
	info, err := FetchInfo(addr, port, "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !info.NeedKey || info.Authorized || len(info.Printers) != 0 {
		t.Fatalf("没口令不该看到打印机: %+v", info)
	}
	info, err = FetchInfo(addr, port, "secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Authorized || len(info.Printers) != 1 || info.Printers[0].Name != "HP1020" {
		t.Fatalf("只该看到共享的那台: %+v", info)
	}
	// 没共享的打印机不能打
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte("x"))
	_ = gz.Close()
	req, _ := http.NewRequest(http.MethodPost, HostURL(addr, port, "/v1/print?printer=私人打印机"), bytes.NewReader(buf.Bytes()))
	req.Header.Set(HeaderKey, "secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || sp.count("私人打印机") != 0 {
		t.Fatalf("未共享打印机应拒绝: %d", resp.StatusCode)
	}
}

func TestAllowedPeer(t *testing.T) {
	for ip, want := range map[string]bool{
		"127.0.0.1": true, "10.147.17.5": true, "192.168.3.26": true, "172.22.1.1": true,
		"100.64.1.1": true, "fd80::1": true, "8.8.8.8": false, "117.148.63.40": false, "100.128.0.1": false,
	} {
		if got := AllowedPeer(net.ParseIP(ip)); got != want {
			t.Errorf("%s: got %v want %v", ip, got, want)
		}
	}
}

func TestStatusText(t *testing.T) {
	if s, ok := StatusText(0, 0); s != "就绪" || !ok {
		t.Fatal(s)
	}
	if s, ok := StatusText(stPaperOut|stPrinting, 0); s != "缺纸" || ok {
		t.Fatal(s)
	}
	if s, ok := StatusText(0, attrWorkOffline); s != "脱机" || ok {
		t.Fatal(s)
	}
}

func TestClassifyInf(t *testing.T) {
	dir, inf, inbox := classifyInf(`C:\Windows\System32\DriverStore\FileRepository\hpcu250u.inf_amd64_abc\hpcu250u.inf`)
	if inbox || inf != "hpcu250u.inf" || !strings.HasSuffix(dir, `hpcu250u.inf_amd64_abc`) {
		t.Fatal(dir, inf, inbox)
	}
	if _, _, inbox := classifyInf(`C:\Windows\System32\DriverStore\FileRepository\prnms009.inf_amd64_x\prnms009.inf`); !inbox {
		t.Fatal("微软自带驱动应按名字装")
	}
	if _, _, inbox := classifyInf(""); !inbox {
		t.Fatal("空路径应按名字装")
	}
}

func TestHostsIn(t *testing.T) {
	_, n24, _ := net.ParseCIDR("10.147.17.0/24")
	_, n16, _ := net.ParseCIDR("10.0.0.0/16")
	got := hostsIn([]*net.IPNet{n24, n16}, map[string]bool{"10.147.17.5": true})
	if len(got) != 253 || got[0] != "10.147.17.1" || got[len(got)-1] != "10.147.17.254" {
		t.Fatalf("got %d: %v..%v", len(got), got[0], got[len(got)-1])
	}
}

func TestConfigRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c", "config.json")
	c, err := LoadConfig(p)
	if err != nil || c.Share.Port != DefaultPort {
		t.Fatal(err, c)
	}
	port, _ := c.FreeLocalPort()
	c.Remotes = append(c.Remotes, Remote{ID: "a", LocalPort: port, Printer: "HP"})
	c.Share.Printers = []string{"HP1020"}
	if err := SaveConfig(p, c); err != nil {
		t.Fatal(err)
	}
	c2, err := LoadConfig(p)
	if err != nil || len(c2.Remotes) != 1 || c2.Remotes[0].Port != DefaultPort || !c2.Share.Shared("hp1020") {
		t.Fatal(err, c2)
	}
	if p2, _ := c2.FreeLocalPort(); p2 == port {
		t.Fatal("端口重复")
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("临时文件残留")
	}
}

func TestUnzipRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "x.zip")
	f, _ := os.Create(zp)
	zw := newZip(f)
	w, _ := zw.Create("../evil.txt")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	f.Close()
	if err := unzip(zp, filepath.Join(dir, "out")); err == nil {
		t.Fatal("应拒绝跳出目录")
	}
}

func newZip(w io.Writer) *zip.Writer { return zip.NewWriter(w) }

func TestRuntimeReload(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	hostPort, localPort := freePort(t), freePort(t)
	c := &Config{Share: ShareConfig{Enabled: true, Port: hostPort, Printers: []string{"HP1020"}}}
	if err := SaveConfig(p, c); err != nil {
		t.Fatal(err)
	}
	sp := &fakeSpool{}
	rt := &Runtime{CfgPath: p, Spool: sp, Log: NewJobLog(""), Name: "本机", Version: "t"}
	rt.Start()
	defer rt.Stop()
	if _, err := FetchInfo("127.0.0.1", hostPort, "", time.Second); err != nil {
		t.Fatal("共享端没起来:", err)
	}

	// 加一台指向自己的远程打印机，改完设置文件后自动生效
	time.Sleep(20 * time.Millisecond)
	c.Remotes = []Remote{{ID: "r1", HostName: "本机", Addrs: []string{"127.0.0.1"}, Port: hostPort, Printer: "HP1020", LocalName: "远程HP", LocalPort: localPort}}
	if err := SaveConfig(p, c); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Second)
	_ = os.Chtimes(p, future, future)
	waitFor(t, func() bool {
		conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(localPort))
		if err != nil {
			return false
		}
		_, _ = conn.Write([]byte("hello"))
		_ = conn.(*net.TCPConn).CloseWrite()
		_, _ = io.ReadAll(conn)
		conn.Close()
		return true
	})
	waitFor(t, func() bool { return sp.count("HP1020") == 1 })

	// 关掉共享
	c.Share.Enabled = false
	_ = SaveConfig(p, c)
	future = future.Add(time.Second)
	_ = os.Chtimes(p, future, future)
	waitFor(t, func() bool {
		_, err := FetchInfo("127.0.0.1", hostPort, "", 300*time.Millisecond)
		return err != nil
	})
}

type slowSpool struct {
	fakeSpool
	mu    sync.Mutex
	calls int
	delay time.Duration
}

func (s *slowSpool) Printers() ([]PrinterInfo, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	time.Sleep(s.delay)
	return s.fakeSpool.Printers()
}

// 读打印机列表很慢时，只有第一次要等，之后都直接拿缓存
func TestCachedSpoolDoesNotBlock(t *testing.T) {
	sp := &slowSpool{delay: 300 * time.Millisecond}
	c := Cached(sp, 50*time.Millisecond)
	if l, err := c.Printers(); err != nil || len(l) != 2 {
		t.Fatal(l, err)
	}
	time.Sleep(80 * time.Millisecond) // 过期
	start := time.Now()
	for i := 0; i < 5; i++ {
		if l, _ := c.Printers(); len(l) != 2 {
			t.Fatal("缓存应仍可用")
		}
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("过期后不应阻塞，用了 %v", d)
	}
	waitFor(t, func() bool { sp.mu.Lock(); defer sp.mu.Unlock(); return sp.calls == 2 })
}

type archSpool struct {
	fakeSpool
	dir string
}

func (s archSpool) DriverPackage(driver string) (*DriverPkg, error) {
	return &DriverPkg{Name: driver, Dir: s.dir, Inf: "x.inf", Env: "Windows NT x86"}, nil
}

// 共享端是 32 位系统时，驱动包不拷，提示本机手动装
func TestDownloadDriverArchMismatch(t *testing.T) {
	driverDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(driverDir, "x.inf"), []byte("test driver"), 0600); err != nil {
		t.Fatal(err)
	}
	h := &Host{Spool: &archSpool{dir: driverDir}, Log: NewJobLog(""), Name: "win7"}
	h.SetConfig(ShareConfig{Enabled: true, Printers: []string{"HP1020"}})
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	_, err := DownloadDriver(host, p, "", "HP1020", t.TempDir())
	if !errors.Is(err, ErrDriverArch) {
		t.Fatalf("应提示位数不同: %v", err)
	}
}
