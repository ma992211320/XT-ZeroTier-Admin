package meshcorecheck

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

func CheckPort(address string) error {
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return fmt.Errorf("分流内核端口 %s 被占用或不可绑定，请先停止旧 XT 后台：%w", address, err)
	}
	return listener.Close()
}

func ProbeController(ctx context.Context, address, secret string) error {
	request, err := http.NewRequestWithContext(ctx, "GET", "http://"+address+"/version", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	transport := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: time.Second}).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("本地管理接口发生重定向") }}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("管理接口 %s 未就绪：%w", address, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("管理接口 %s 返回 HTTP %d；可能存在旧内核或认证不一致", address, response.StatusCode)
	}
	var version struct {
		Version string `json:"version"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&version); err != nil || version.Version == "" {
		return fmt.Errorf("管理接口 %s 未返回有效的内核版本", address)
	}
	return nil
}

// SessionTail reports the current launch, not a previous attempt's error or just
// a harmless final warning. Bound disk reads even for a long-running audit log.
func SessionTail(path string) string {
	tail := sessionLog(path)
	lines := strings.Split(strings.TrimSpace(tail), "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return strings.Join(lines, "\n")
}

func SessionFailure(path string) string { return FatalStartup(sessionLog(path)) }

func sessionLog(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "读取启动日志失败：" + err.Error()
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err.Error()
	}
	offset := info.Size() - 32768
	if offset < 0 {
		offset = 0
	}
	f.Seek(offset, io.SeekStart)
	raw, _ := io.ReadAll(io.LimitReader(f, 32768))
	tail := string(raw)
	if i := strings.LastIndex(tail, "XT_POLICY "); i >= 0 {
		tail = tail[i:]
	} else if offset > 0 {
		if i := strings.IndexByte(tail, '\n'); i >= 0 {
			tail = tail[i+1:]
		}
	}
	return tail
}

func FatalStartup(tail string) string {
	for _, line := range strings.Split(tail, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "level=fatal") || strings.Contains(lower, "level=panic") {
			return line
		}
		if strings.Contains(lower, "level=error") && (strings.Contains(lower, "external controller listen error") || strings.Contains(lower, "start dns server") || strings.Contains(lower, "start tun listening error")) {
			return line
		}
	}
	return ""
}
