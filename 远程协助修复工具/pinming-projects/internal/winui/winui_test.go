package winui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebView2VersionOK(t *testing.T) {
	cases := []struct {
		ver  string
		want bool
	}{
		{"", false},
		{"   ", false},
		{"0.0.0.0", false},
		{" 0.0.0.0 ", false},
		{"131.0.2903.112", true},
		{"1.0.0.0", true},
	}
	for _, c := range cases {
		if got := webView2VersionOK(c.ver); got != c.want {
			t.Fatalf("webView2VersionOK(%q)=%v，期望 %v", c.ver, got, c.want)
		}
	}
}

func TestAppendLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "PinmingProjects", "ui.log")
	AppendLog(path, "界面启动 v1.0.1")
	AppendLog(path, "WebView2 未安装")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "界面启动 v1.0.1") || !strings.Contains(s, "WebView2 未安装") {
		t.Fatalf("日志内容不对: %s", s)
	}
}

func TestIsAccessDenied(t *testing.T) {
	if IsAccessDenied(nil) {
		t.Fatal("nil 不应算拒绝访问")
	}
	err := &os.PathError{Op: "open", Path: `C:\ProgramData\PinmingProjects\storaged.json`, Err: os.ErrPermission}
	if !IsAccessDenied(err) {
		t.Fatal("PathError+ErrPermission 应识别")
	}
	if !IsAccessDenied(fmt.Errorf("open c:\\ProgramData\\PinmingProjects\\storaged.json: Access is denied.")) {
		t.Fatal("英文 Access is denied 应识别")
	}
	if !IsAccessDenied(fmt.Errorf("open ...: 拒绝访问。")) {
		t.Fatal("中文拒绝访问应识别")
	}
}

func TestEnsureWebView2WhenInstalled(t *testing.T) {
	if !WebView2Installed() {
		t.Skip("本机未装 WebView2，避免单测弹框")
	}
	if !EnsureWebView2("测试", filepath.Join(t.TempDir(), "ui.log")) {
		t.Fatal("已安装 WebView2 时应放行")
	}
}

func TestShellParams(t *testing.T) {
	if ShellParams(nil) != "" || ShellParams([]string{"", "  "}) != "" {
		t.Fatal("空参数应得到空串")
	}
	if got := ShellParams([]string{"-tray", "-wait-pid", "12"}); got != "-tray -wait-pid 12" {
		t.Fatalf("普通参数: %q", got)
	}
	if got := ShellParams([]string{`C:\Program Files\a.exe`}); got != `"C:\Program Files\a.exe"` {
		t.Fatalf("含空格应加引号: %q", got)
	}
}
