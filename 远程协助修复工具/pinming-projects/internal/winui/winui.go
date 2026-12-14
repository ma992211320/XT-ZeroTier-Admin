// Package winui 给两端界面启动用：检测 WebView2、弹错误框、写启动日志。
//
// exe 是 windowsgui 子系统，双击没有控制台。失败时如果只 fmt.Println，
// 用户看到的就是「没反应」。这里用 MessageBox 把原因说出来。
package winui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WebView2DownloadURL 微软 WebView2 Evergreen 下载页。
const WebView2DownloadURL = "https://developer.microsoft.com/microsoft-edge/webview2/"

// webView2ClientID 与安装脚本 WebView2NeedsInstall 用的是同一个 Evergreen 客户端 GUID。
const webView2ClientID = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

// webView2VersionOK 注册表 pv 有值且不是占位 0.0.0.0 才算已安装。
func webView2VersionOK(ver string) bool {
	v := strings.TrimSpace(ver)
	return v != "" && v != "0.0.0.0"
}

// StorageLogPath 储存端界面启动日志。
// 不放 ProgramData：那个目录可能已被收成仅管理员可写，未提权时连日志都写不进去。
func StorageLogPath() string {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		dir = os.Getenv("APPDATA")
	}
	if dir == "" {
		return filepath.Join(os.TempDir(), "PinmingProjects", "ui.log")
	}
	return filepath.Join(dir, "PinmingProjects", "ui.log")
}

// IsAccessDenied 是否是 Windows「拒绝访问」。未提权读写 ProgramData 时最常见。
func IsAccessDenied(err error) bool {
	if err == nil {
		return false
	}
	var pe *os.PathError
	if errors.As(err, &pe) && pe != nil && isDeniedErrno(pe.Err) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "access is denied") ||
		strings.Contains(err.Error(), "拒绝访问")
}

// ClientLogPath 用户端界面启动日志。
func ClientLogPath() string {
	dir := os.Getenv("APPDATA")
	if dir == "" {
		return filepath.Join(os.TempDir(), "PinmingProjects", "ui.log")
	}
	return filepath.Join(dir, "PinmingProjects", "ui.log")
}

// AppendLog 往启动日志追加一行。写失败忽略，不能挡住弹框。
func AppendLog(path, msg string) {
	if path == "" || msg == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

// EnsureWebView2 没有运行时则记日志、弹框并可选打开下载页。返回 false 表示不要继续开界面。
func EnsureWebView2(appTitle, logPath string) bool {
	if WebView2Installed() {
		return true
	}
	AppendLog(logPath, "WebView2 未安装")
	OfferWebView2Download(appTitle,
		"本机缺少 Microsoft Edge WebView2 运行时，界面无法打开。\n请安装后重试。\n\n是否打开微软下载页？")
	return false
}

// ShellParams 把参数拼成 ShellExecute 的 lpParameters，含空格时加引号。
func ShellParams(args []string) string {
	var parts []string
	for _, a := range args {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if strings.ContainsAny(a, " \t\"") {
			parts = append(parts, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
			continue
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// ReportError 记日志并弹出错误框。
func ReportError(appTitle, logPath, msg string) {
	AppendLog(logPath, msg)
	ShowError(appTitle, msg)
}
