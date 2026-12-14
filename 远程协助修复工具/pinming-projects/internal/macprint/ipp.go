// Package macprint XT远程打印 Mac 版（使用端）专用：和 macOS 的打印系统 CUPS 打交道。
//
// Mac 上大多没有办公室那台打印机的驱动，所以 Mac 版走 PDF 模式：
// 本机打印队列用自带的 PPD，CUPS 不转换、直接把 PDF 送到 socket://127.0.0.1:本机端口，
// 后台服务（rprint.Forwarder）收下后连同打印选项发给共享端的 /v1/print-pdf。
//
// 打印选项（份数、双面、纸张、纸盒、彩色）和文档名不在 PDF 里，要用 IPP 问本机 CUPS。
// 这里只实现了用得到的一小部分 IPP（RFC 8010）。包里没有 cgo，Linux 上也能编译和跑测试。
package macprint

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// IPP 标签。
const (
	tagOperation   = 0x01
	tagJob         = 0x02
	tagEnd         = 0x03
	tagInteger     = 0x21
	tagBoolean     = 0x22
	tagEnum        = 0x23
	tagRange       = 0x33
	tagBegCollect  = 0x34
	tagEndCollect  = 0x37
	tagKeyword     = 0x44
	tagURI         = 0x45
	tagCharset     = 0x47
	tagLanguage    = 0x48
	tagName        = 0x42
	tagMemberName  = 0x4A
	opGetJobs      = 0x000A
	jobStateActive = 5 // processing
)

// cupsSocket macOS 上 CUPS 的本机套接字，launchd 按需拉起 cupsd。
const cupsSocket = "/private/var/run/cupsd"

// ippAttr 请求里的一个属性。
type ippAttr struct {
	tag    byte
	name   string
	values []string
}

// encodeRequest 拼一个 IPP 请求（只有操作属性组）。
func encodeRequest(op uint16, reqID uint32, attrs []ippAttr) []byte {
	var b bytes.Buffer
	b.Write([]byte{2, 0})
	_ = binary.Write(&b, binary.BigEndian, op)
	_ = binary.Write(&b, binary.BigEndian, reqID)
	b.WriteByte(tagOperation)
	for _, a := range attrs {
		for i, v := range a.values {
			name := a.name
			if i > 0 {
				name = "" // 同一属性的后续值不带名字
			}
			b.WriteByte(a.tag)
			_ = binary.Write(&b, binary.BigEndian, uint16(len(name)))
			b.WriteString(name)
			_ = binary.Write(&b, binary.BigEndian, uint16(len(v)))
			b.WriteString(v)
		}
	}
	b.WriteByte(tagEnd)
	return b.Bytes()
}

// ippJob 响应里的一个作业：属性名 → 值（都转成字符串）。
type ippJob map[string][]string

func (j ippJob) get(name string) string {
	if v := j[name]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func (j ippJob) int(name string) int {
	n, _ := strconv.Atoi(j.get(name))
	return n
}

// decodeJobs 解出响应状态和每个作业组的属性。集合（如 media-col）整体跳过。
func decodeJobs(data []byte) (status uint16, jobs []ippJob, err error) {
	if len(data) < 8 {
		return 0, nil, errors.New("IPP 响应太短")
	}
	status = binary.BigEndian.Uint16(data[2:4])
	p := 8
	var cur ippJob
	var last string
	depth := 0
	for p < len(data) {
		tag := data[p]
		p++
		if tag == tagEnd {
			break
		}
		if tag < 0x10 { // 属性组开始
			if cur != nil {
				jobs = append(jobs, cur)
				cur = nil
			}
			if tag == tagJob {
				cur = ippJob{}
			}
			last = ""
			continue
		}
		if p+2 > len(data) {
			return status, nil, errors.New("IPP 响应不完整")
		}
		nl := int(binary.BigEndian.Uint16(data[p:]))
		p += 2
		if p+nl+2 > len(data) {
			return status, nil, errors.New("IPP 响应不完整")
		}
		name := string(data[p : p+nl])
		p += nl
		vl := int(binary.BigEndian.Uint16(data[p:]))
		p += 2
		if p+vl > len(data) {
			return status, nil, errors.New("IPP 响应不完整")
		}
		val := data[p : p+vl]
		p += vl

		switch tag {
		case tagBegCollect:
			depth++
			continue
		case tagEndCollect:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth > 0 || tag == tagMemberName || cur == nil {
			continue
		}
		var s string
		switch tag {
		case tagInteger, tagEnum:
			if len(val) == 4 {
				s = strconv.Itoa(int(int32(binary.BigEndian.Uint32(val))))
			}
		case tagBoolean:
			if len(val) == 1 && val[0] != 0 {
				s = "true"
			} else {
				s = "false"
			}
		case tagRange:
			if len(val) == 8 {
				lo := int32(binary.BigEndian.Uint32(val))
				hi := int32(binary.BigEndian.Uint32(val[4:]))
				s = fmt.Sprintf("%d-%d", lo, hi)
			}
		default:
			s = string(val)
		}
		if name == "" {
			name = last
		} else {
			last = name
		}
		if name != "" {
			cur[name] = append(cur[name], s)
		}
	}
	if cur != nil {
		jobs = append(jobs, cur)
	}
	return status, jobs, nil
}

// jobAttrs 要问的作业属性：IPP 标准名和 PPD 选项名都问，macOS 打印对话框两种都可能用。
var jobAttrs = []string{
	"job-id", "job-state", "job-name", "job-originating-user-name",
	"copies", "sides", "media", "media-source", "print-color-mode",
	"Duplex", "PageSize", "InputSlot", "ColorModel",
}

// ippClient 发 IPP 请求给本机 CUPS。优先走本机套接字（以 root 身份运行时能看到别人作业的文档名），
// 不行再走 localhost:631。
type ippClient struct {
	socket string
	tcp    string
	user   string
}

func newIPPClient() *ippClient {
	return &ippClient{socket: cupsSocket, tcp: "localhost:631", user: "root"}
}

func (c *ippClient) do(path string, body []byte) ([]byte, error) {
	try := func(dial func(ctx context.Context, network, addr string) (net.Conn, error), peerCred bool) ([]byte, error) {
		tr := &http.Transport{DialContext: dial, DisableKeepAlives: true}
		defer tr.CloseIdleConnections()
		req, err := http.NewRequest(http.MethodPost, "http://localhost"+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/ipp")
		if peerCred {
			req.Header.Set("Authorization", "PeerCred "+c.user)
		}
		resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("CUPS 返回 HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	}
	var d net.Dialer
	unix := func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialContext(ctx, "unix", c.socket) }
	tcp := func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialContext(ctx, "tcp", c.tcp) }
	if c.socket != "" {
		if out, err := try(unix, true); err == nil {
			return out, nil
		}
		if out, err := try(unix, false); err == nil {
			return out, nil
		}
	}
	return try(tcp, false)
}

// activeJob 这个队列当前正在送出的作业（job-state=processing，有多个取最早的）。
func (c *ippClient) activeJob(queue string) (ippJob, error) {
	path := "/printers/" + url.PathEscape(queue)
	req := encodeRequest(opGetJobs, 1, []ippAttr{
		{tagCharset, "attributes-charset", []string{"utf-8"}},
		{tagLanguage, "attributes-natural-language", []string{"zh-cn"}},
		{tagURI, "printer-uri", []string{"ipp://localhost" + path}},
		{tagName, "requesting-user-name", []string{c.user}},
		{tagKeyword, "which-jobs", []string{"not-completed"}},
		{tagKeyword, "requested-attributes", jobAttrs},
	})
	out, err := c.do(path, req)
	if err != nil {
		return nil, err
	}
	status, jobs, err := decodeJobs(out)
	if err != nil {
		return nil, err
	}
	if status >= 0x0100 {
		return nil, fmt.Errorf("CUPS 返回状态 0x%04x", status)
	}
	var active []ippJob
	for _, j := range jobs {
		if j.int("job-state") == jobStateActive {
			active = append(active, j)
		}
	}
	if len(active) == 0 {
		return nil, errors.New("没有正在打印的作业")
	}
	sort.Slice(active, func(a, b int) bool { return active[a].int("job-id") < active[b].int("job-id") })
	return active[0], nil
}
