//go:build windows

package winplace

import (
	"fmt"
	"strings"
	"time"

	"pinming-projects/internal/winsys"
)

func doFixWebClient() (string, error) {
	out, err := winsys.RunHidden(15*time.Second, "sc", "config", "WebClient", "start=", "auto")
	if err != nil {
		return "", fmt.Errorf("设置 WebClient 开机启动失败: %s", firstLine(out+" "+err.Error()))
	}
	out, err = winsys.RunHidden(15*time.Second, "sc", "start", "WebClient")
	if err == nil || strings.Contains(out, "1056") || strings.Contains(err.Error(), "1056") {
		return "WebClient 服务已设为自动启动并正在运行。", nil
	}
	return "", fmt.Errorf("启动 WebClient 失败: %s", firstLine(out+" "+err.Error()))
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return "未知错误"
	}
	return s
}
