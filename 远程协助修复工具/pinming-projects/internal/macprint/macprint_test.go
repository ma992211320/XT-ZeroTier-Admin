package macprint

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pinming-projects/internal/rprint"
)

// respBuilder 拼一个假的 CUPS Get-Jobs 响应。
type respBuilder struct{ b bytes.Buffer }

func newResp() *respBuilder {
	r := &respBuilder{}
	r.b.Write([]byte{2, 0, 0, 0, 0, 0, 0, 1}) // 版本 2.0，状态 successful-ok，请求号 1
	r.b.WriteByte(tagOperation)
	r.attr(tagCharset, "attributes-charset", []byte("utf-8"))
	return r
}

func (r *respBuilder) attr(tag byte, name string, val []byte) *respBuilder {
	r.b.WriteByte(tag)
	_ = binary.Write(&r.b, binary.BigEndian, uint16(len(name)))
	r.b.WriteString(name)
	_ = binary.Write(&r.b, binary.BigEndian, uint16(len(val)))
	r.b.Write(val)
	return r
}

func (r *respBuilder) str(tag byte, name, v string) *respBuilder { return r.attr(tag, name, []byte(v)) }

func (r *respBuilder) num(tag byte, name string, n int32) *respBuilder {
	v := make([]byte, 4)
	binary.BigEndian.PutUint32(v, uint32(n))
	return r.attr(tag, name, v)
}

func (r *respBuilder) job() *respBuilder { r.b.WriteByte(tagJob); return r }

func (r *respBuilder) bytes() []byte { r.b.WriteByte(tagEnd); return r.b.Bytes() }

func sampleResponse() []byte {
	r := newResp()
	// 排队中的作业
	r.job().num(tagInteger, "job-id", 41).num(tagEnum, "job-state", 3).str(tagName, "job-name", "排队的")
	// 正在送出的作业，带一个 media-col 集合（要整体跳过）
	r.job().num(tagInteger, "job-id", 40).num(tagEnum, "job-state", 5).
		str(tagName, "job-name", "季度报表.xlsx").
		str(tagName, "job-originating-user-name", "zhangsan").
		num(tagInteger, "copies", 2).
		attr(tagBegCollect, "media-col", nil).
		str(tagMemberName, "", "media-size").
		attr(tagBegCollect, "", nil).
		str(tagMemberName, "", "x-dimension").num(tagInteger, "", 21000).
		attr(tagEndCollect, "", nil).
		attr(tagEndCollect, "", nil).
		str(tagKeyword, "Duplex", "DuplexNoTumble").
		str(tagKeyword, "PageSize", "A3").
		str(tagKeyword, "InputSlot", "Tray2").
		str(tagKeyword, "ColorModel", "Gray").
		attr(tagRange, "page-ranges", []byte{0, 0, 0, 1, 0, 0, 0, 3})
	return r.bytes()
}

func TestDecodeJobs(t *testing.T) {
	status, jobs, err := decodeJobs(sampleResponse())
	if err != nil || status != 0 || len(jobs) != 2 {
		t.Fatalf("status=%d jobs=%d err=%v", status, len(jobs), err)
	}
	j := jobs[1]
	if j.get("job-name") != "季度报表.xlsx" || j.int("copies") != 2 || j.get("page-ranges") != "1-3" {
		t.Fatalf("属性不对: %v", j)
	}
	if _, ok := j["x-dimension"]; ok {
		t.Fatal("集合成员不该混进作业属性")
	}
	if _, _, err := decodeJobs([]byte{2, 0, 0, 0, 0, 0, 0, 1, tagJob, tagName, 0, 9}); err == nil {
		t.Fatal("截断的响应应报错")
	}
}

func TestEncodeRequest(t *testing.T) {
	b := encodeRequest(opGetJobs, 7, []ippAttr{{tagKeyword, "requested-attributes", []string{"copies", "sides"}}})
	want := []byte{2, 0, 0, 0x0A, 0, 0, 0, 7, tagOperation,
		tagKeyword, 0, 20}
	want = append(want, "requested-attributes"...)
	want = append(want, 0, 6)
	want = append(want, "copies"...)
	want = append(want, tagKeyword, 0, 0, 0, 5)
	want = append(want, "sides"...)
	want = append(want, tagEnd)
	if !bytes.Equal(b, want) {
		t.Fatalf("编码不对\n%v\n%v", b, want)
	}
}

func TestOptionsFromJob(t *testing.T) {
	_, jobs, _ := decodeJobs(sampleResponse())
	o := optionsFromJob(jobs[1])
	want := rprint.PDFOptions{Copies: 2, Sides: "two-sided-long-edge", Media: "A3", Source: "2", Color: "monochrome"}
	if o != want {
		t.Fatalf("got %+v", o)
	}
	// IPP 标准名优先
	o = optionsFromJob(ippJob{"sides": {"two-sided-short-edge"}, "Duplex": {"None"}, "media": {"iso_a4_210x297mm"}, "media-source": {"tray-3"}, "print-color-mode": {"color"}})
	if o.Sides != "two-sided-short-edge" || o.Media != "A4" || o.Source != "3" || o.Color != "color" {
		t.Fatalf("got %+v", o)
	}
	if trayNumber("Auto") != "" || trayNumber("Tray12") != "12" {
		t.Fatal("trayNumber")
	}
}

// 在 unix 套接字上起一个假的 CUPS，检查请求并回复 sampleResponse。
func TestActiveJobOverSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "cupsd")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("不支持 unix 套接字:", err)
	}
	var gotPath, gotAuth string
	var gotBody []byte
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/ipp")
		_, _ = w.Write(sampleResponse())
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	s := &Spooler{c: &ippClient{socket: sock, tcp: "127.0.0.1:1", user: "root"}}
	doc, user := s.CurrentDoc("XT_Canon")
	if doc != "季度报表.xlsx" || user != "zhangsan" {
		t.Fatalf("作业名不对: %q %q", doc, user)
	}
	if gotPath != "/printers/XT_Canon" || gotAuth != "PeerCred root" {
		t.Fatalf("请求不对: %s %s", gotPath, gotAuth)
	}
	if !bytes.Contains(gotBody, []byte("ipp://localhost/printers/XT_Canon")) || !bytes.Contains(gotBody, []byte("not-completed")) {
		t.Fatal("请求体缺属性")
	}
	o, ok := s.JobOptions("XT_Canon")
	if !ok || o.Copies != 2 || o.Source != "2" {
		t.Fatalf("选项不对: %+v %v", o, ok)
	}
}

func TestActiveJobUnavailable(t *testing.T) {
	s := &Spooler{c: &ippClient{socket: filepath.Join(t.TempDir(), "none"), tcp: "127.0.0.1:1", user: "root"}}
	start := time.Now()
	if doc, _ := s.CurrentDoc("X"); doc != "" {
		t.Fatal("连不上应返回空")
	}
	if _, ok := s.JobOptions("X"); ok {
		t.Fatal("连不上应返回 false")
	}
	if time.Since(start) > 15*time.Second {
		t.Fatal("连不上时太慢")
	}
}

func TestQueueName(t *testing.T) {
	if got := QueueName("Canon iR-ADV C3520 (办公室)", nil); got != "XT_Canon_iR_ADV_C3520" {
		t.Fatalf("got %s", got)
	}
	if got := QueueName("办公室打印机", nil); got != "XT_Printer" {
		t.Fatalf("got %s", got)
	}
	taken := map[string]bool{"XT_HP": true, "XT_HP_2": true}
	if got := QueueName("HP", func(s string) bool { return taken[s] }); got != "XT_HP_3" {
		t.Fatalf("got %s", got)
	}
}

func TestBuildPPD(t *testing.T) {
	p := BuildPPD("Canon iR-ADV C3520", &rprint.PrinterCaps{Duplex: true, Color: false, Media: []string{"A3", "A4", "B4"}, Sources: []string{"纸盒1", "手送\"纸盘"}})
	for _, want := range []string{
		`*cupsFilter2: "application/vnd.cups-pdf application/pdf 0 -"`,
		`*DefaultPageSize: A4`, `*PageSize A3/A3:`, `*Duplex DuplexTumble/`,
		`*InputSlot Tray2/Tray 2: ""`, `*zh_CN.InputSlot Tray1/纸盒1: ""`, `*zh_CN.InputSlot Tray2/手送 纸盘: ""`,
		`*ColorDevice: False`, `*NickName: "XT Remote Print - Canon iR-ADV C3520"`,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("PPD 缺 %s", want)
		}
	}
	if strings.Contains(p, "*PageSize Letter") || strings.Contains(p, "*OpenUI *ColorModel") {
		t.Error("不支持的纸张和彩色不该出现")
	}
	// 能力未知时给常用选项
	d := BuildPPD("办公室", nil)
	if !strings.Contains(d, "*PageSize Letter") || !strings.Contains(d, "*OpenUI *ColorModel") || !strings.Contains(d, `*NickName: "XT Remote Print PDF"`) {
		t.Error("默认 PPD 不对")
	}
}

func TestTestPagePDF(t *testing.T) {
	b := TestPagePDF("Zhang's MacBook (Pro)", time.Date(2026, 10, 22, 9, 30, 0, 0, time.Local))
	if !bytes.HasPrefix(b, []byte("%PDF-1.4")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatal("PDF 头尾不对")
	}
	if !bytes.Contains(b, []byte(`From: Zhang's MacBook \(Pro\)`)) {
		t.Fatal("括号没转义")
	}
	// xref 里的偏移要指向真正的对象
	i := bytes.LastIndex(b, []byte("startxref\n"))
	var xref int
	for _, c := range b[i+10:] {
		if c < '0' || c > '9' {
			break
		}
		xref = xref*10 + int(c-'0')
	}
	if !bytes.HasPrefix(b[xref:], []byte("xref\n")) {
		t.Fatal("startxref 偏移不对")
	}
	lines := strings.Split(string(b[xref:]), "\n")
	for n := 1; n <= 5; n++ {
		var off int
		for _, c := range lines[2+n][:10] {
			off = off*10 + int(c-'0')
		}
		if !bytes.HasPrefix(b[off:], []byte(fmt.Sprintf("%d 0 obj", n))) {
			t.Fatalf("对象 %d 偏移不对", n)
		}
	}
}
