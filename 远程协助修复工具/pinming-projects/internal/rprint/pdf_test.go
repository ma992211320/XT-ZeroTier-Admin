package rprint

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

type fakePDF struct {
	mu   sync.Mutex
	data [][]byte
	docs []string
	opts []PDFOptions
}

func (f *fakePDF) PrintPDF(printer, doc, path string, o PDFOptions) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data = append(f.data, b)
	f.docs = append(f.docs, doc)
	f.opts = append(f.opts, o)
	return nil
}

func (f *fakePDF) Caps(string) *PrinterCaps {
	return &PrinterCaps{Duplex: true, Media: []string{"A4", "A3"}, Sources: []string{"纸盒1", "纸盒2", "手送纸盘"}}
}

func (f *fakePDF) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.data)
}

func TestParsePDFOptions(t *testing.T) {
	q := url.Values{
		"copies": {"3"}, "sides": {"DuplexNoTumble"}, "media": {"iso_a3_297x420mm"},
		"source": {"2"}, "color": {"monochrome"}, "pages": {"1-3, 5"},
	}
	o := ParsePDFOptions(q)
	want := PDFOptions{Copies: 3, Sides: "two-sided-long-edge", Media: "A3", Source: "2", Color: "monochrome", Pages: "1-3,5"}
	if o != want {
		t.Fatalf("got %+v", o)
	}
	// 不认识、不合法的值都丢掉
	o = ParsePDFOptions(url.Values{"copies": {"abc"}, "sides": {"x"}, "media": {"A9"}, "source": {"auto"}, "pages": {"1;rm"}})
	if o != (PDFOptions{}) {
		t.Fatalf("应全部按默认: %+v", o)
	}
	if ParsePDFOptions(url.Values{"copies": {"5000"}}).Copies != 999 {
		t.Fatal("份数应封顶 999")
	}
	// 往返
	if ParsePDFOptions(want.Values()) != want {
		t.Fatal("Values 往返不一致")
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{"A4": "A4", "iso_a4_210x297mm": "A4", "na_letter_8.5x11in": "Letter", "jis_b5_182x257mm": "B5", "Legal": "Legal", "a4.Fullbleed": "A4", "": ""}
	for in, want := range cases {
		if got := NormalizeMedia(in); got != want {
			t.Errorf("NormalizeMedia(%q)=%q 应为 %q", in, got, want)
		}
	}
	if NormalizeSides("DuplexTumble") != "two-sided-short-edge" || NormalizeSides("None") != "one-sided" {
		t.Error("NormalizeSides")
	}
	if NormalizeColor("Gray") != "monochrome" || NormalizeColor("RGB") != "color" || NormalizeColor("x") != "" {
		t.Error("NormalizeColor")
	}
}

func TestSumatraSettings(t *testing.T) {
	o := PDFOptions{Copies: 2, Sides: "two-sided-long-edge", Media: "A4", Source: "纸盒2", Color: "monochrome", Pages: "1-3"}
	if got := SumatraSettings(o); got != "1-3,duplexlong,monochrome,paper=a4,bin=纸盒2,2x" {
		t.Fatalf("got %s", got)
	}
	if got := SumatraSettings(PDFOptions{Copies: 1, Media: "A4", Fit: true}); got != "paper=a4,1x,fit" {
		t.Fatalf("fit: %s", got)
	}
	if SumatraSettings(PDFOptions{}) != "" {
		t.Fatal("默认应为空")
	}
	if SumatraSettings(PDFOptions{Media: "B5"}) != "" {
		t.Fatal("SumatraPDF 不认 B5，应不传")
	}
	if ResolveSource("2", []string{"纸盒1", "纸盒2"}) != "纸盒2" || ResolveSource("9", []string{"纸盒1"}) != "" || ResolveSource("手送", nil) != "手送" {
		t.Fatal("ResolveSource")
	}
}

func postPDF(t *testing.T, addr string, port int, query string, body []byte) (int, PrintResult) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write(body)
	_ = gz.Close()
	resp, err := http.Post(HostURL(addr, port, "/v1/print-pdf?"+query), "application/pdf", &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var res PrintResult
	_ = json.NewDecoder(resp.Body).Decode(&res)
	return resp.StatusCode, res
}

func TestHostPrintPDF(t *testing.T) {
	h, _, addr, port := newHost(t, "")

	// 没有 PDF 打印程序时：info 不报 pdf，接口返回 501
	info, err := FetchInfo(addr, port, "", time.Second)
	if err != nil || info.PDF {
		t.Fatalf("不该支持 PDF: %+v %v", info, err)
	}
	if code, _ := postPDF(t, addr, port, "printer=HP1020", []byte("%PDF-1.4 x")); code != http.StatusNotImplemented {
		t.Fatalf("应 501，得 %d", code)
	}

	pdf := &fakePDF{}
	h.PDF = pdf
	info, _ = FetchInfo(addr, port, "", time.Second)
	if !info.PDF {
		t.Fatal("应报告支持 PDF")
	}
	body := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("page "), 10000)...)
	code, res := postPDF(t, addr, port, "printer=HP1020&doc=报价单&from=MacBook&copies=2&sides=two-sided-long-edge&source=3", body)
	if code != http.StatusOK || !res.OK {
		t.Fatalf("打印失败 %d %+v", code, res)
	}
	if !bytes.Equal(pdf.data[0], body) {
		t.Fatal("收到的 PDF 不一致")
	}
	if pdf.docs[0] != "报价单（来自 MacBook）" {
		t.Fatalf("作业名不对: %s", pdf.docs[0])
	}
	if o := pdf.opts[0]; o.Copies != 2 || o.Sides != "two-sided-long-edge" || o.Source != "手送纸盘" {
		t.Fatalf("选项不对: %+v", o)
	}
	// 不是 PDF
	if code, _ := postPDF(t, addr, port, "printer=HP1020", []byte("\x1bE PCL")); code != http.StatusUnsupportedMediaType {
		t.Fatalf("应 415，得 %d", code)
	}
	// 没共享的打印机
	if code, _ := postPDF(t, addr, port, "printer=私人打印机", body); code != http.StatusNotFound {
		t.Fatalf("应 404，得 %d", code)
	}
	// 临时文件都清掉了
	if left, _ := filepath.Glob(filepath.Join(h.TempDir, "*")); len(left) != 0 {
		t.Fatalf("临时文件没删: %v", left)
	}

	caps, err := FetchCaps(addr, port, "", "HP1020", time.Second)
	if err != nil || !caps.Duplex || len(caps.Sources) != 3 {
		t.Fatalf("caps 不对: %+v %v", caps, err)
	}
	if _, err := FetchCaps(addr, port, "", "私人打印机", time.Second); err == nil {
		t.Fatal("没共享的打印机应报错")
	}
}

func TestForwardPDFMode(t *testing.T) {
	h, sp, addr, port := newHost(t, "")
	pdf := &fakePDF{}
	h.PDF = pdf
	fw := &Forwarder{
		R:     Remote{HostName: "打印机电脑", Addrs: []string{addr}, Port: port, Printer: "HP1020", LocalName: "HP1020（办公室）", Queue: "XT_HP1020", LocalPort: freePort(t), Mode: ModePDF},
		Spool: &fakeSpool{}, Log: NewJobLog(""), From: "MacBook",
		Options: func(queue string) (PDFOptions, bool) {
			if queue != "XT_HP1020" {
				t.Errorf("应按队列名取选项，得 %s", queue)
			}
			return PDFOptions{Copies: 2, Sides: "two-sided-short-edge", Media: "A4"}, true
		},
	}
	if err := fw.Start(); err != nil {
		t.Fatal(err)
	}
	defer fw.Stop()

	body := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("mac page "), 20000)...)
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(fw.R.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write(body)
	_ = c.(*net.TCPConn).CloseWrite()
	_, _ = io.ReadAll(c)
	c.Close()

	waitFor(t, func() bool { return pdf.count() == 1 })
	if !bytes.Equal(pdf.data[0], body) {
		t.Fatal("PDF 不一致")
	}
	if o := pdf.opts[0]; o.Copies != 2 || o.Sides != "two-sided-short-edge" || o.Media != "A4" {
		t.Fatalf("选项没带过去: %+v", o)
	}
	if sp.count("HP1020") != 0 {
		t.Fatal("PDF 模式不该走原样打印")
	}
}
