package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"pinming-projects/internal/rprint"
)

func newUI(t *testing.T) http.Handler {
	t.Setenv("ProgramData", t.TempDir())
	rt := &rprint.Runtime{CfgPath: rprint.ConfigPath(), Spool: rprint.NewSpooler(), Log: rprint.NewJobLog("")}
	return (&webUI{rt: rt}).handler()
}

func do(h http.Handler, method, host, path, body string, hdr bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	if hdr {
		r.Header.Set(uiHeader, "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 别的网站借 DNS 重绑定或跨站表单改设置：都要挡住
func TestWebUIGuards(t *testing.T) {
	h := newUI(t)
	if w := do(h, "GET", "evil.example.com", "/api/state", "", false); w.Code != http.StatusForbidden {
		t.Fatalf("外部 Host 应拒绝: %d", w.Code)
	}
	if w := do(h, "GET", "127.0.0.1:9641", "/api/state", "", false); w.Code != http.StatusOK {
		t.Fatalf("本机读状态应允许: %d", w.Code)
	}
	if w := do(h, "POST", "127.0.0.1:9641", "/api/share", `{"enabled":false}`, false); w.Code != http.StatusForbidden {
		t.Fatalf("不带自定义头的写请求应拒绝: %d", w.Code)
	}
	if w := do(h, "POST", "localhost:9641", "/api/share", `{"enabled":true,"printers":[]}`, true); !strings.Contains(w.Body.String(), "至少勾选") {
		t.Fatalf("应提示勾选打印机: %s", w.Body.String())
	}
	if w := do(h, "POST", "127.0.0.1:9641", "/api/share", `{"enabled":false,"printers":["HP"],"key":" k "}`, true); !strings.Contains(w.Body.String(), `"error":""`) {
		t.Fatalf("保存失败: %s", w.Body.String())
	}
	cfg, _ := rprint.LoadConfig(rprint.ConfigPath())
	if cfg.Share.Key != "k" || !cfg.Share.Shared("hp") {
		t.Fatalf("设置没保存: %+v", cfg.Share)
	}
	if w := do(h, "POST", "127.0.0.1:9641", "/api/zt-setup", `{"nwid":"xyz"}`, true); !strings.Contains(w.Body.String(), "网络 ID 不对") {
		t.Fatalf("应校验网络 ID: %s", w.Body.String())
	}
}

func TestLocalHost(t *testing.T) {
	for h, want := range map[string]bool{
		"127.0.0.1:9641": true, "localhost:9641": true, "127.0.0.1": true,
		"127.0.0.1:80": false, "192.168.1.5:9641": false, "attacker.com:9641": false,
	} {
		if got := localHost(h); got != want {
			t.Errorf("%s: got %v", h, got)
		}
	}
}

// 页面脚本用到的元素都要在页面里，且只能用 ES5（Win7 上可能只有 IE11）
func TestPageIDsAndES5(t *testing.T) {
	b, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	js := s[strings.Index(s, "<script>"):]
	for _, m := range regexp.MustCompile(`\$\('([A-Za-z0-9]+)'\)`).FindAllStringSubmatch(js, -1) {
		if !strings.Contains(s, `id="`+m[1]+`"`) {
			t.Errorf("缺少 id=%q", m[1])
		}
	}
	if regexp.MustCompile("=>|\\blet |\\bconst |`|\\.forEach\\(|\\.includes\\(|\\basync |\\bawait ").MatchString(js) {
		t.Error("页面脚本里有 IE11 不支持的写法")
	}
}
