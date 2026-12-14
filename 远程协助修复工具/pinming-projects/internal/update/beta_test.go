package update

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBetaVersionCompare(t *testing.T) {
	if !IsBeta("CS1.0.1") || !IsBeta("cs1.0.1") || IsBeta("1.0.68") {
		t.Fatal("IsBeta")
	}
	cases := []struct {
		a, b string
		want int
	}{
		{"CS1.0.11", "CS1.0.2", 1}, // 按数字比，不按字符串
		{"CS1.0.2", "CS1.0.11", -1},
		{"cs1.0.3", "CS1.0.3", 0},
		{"1.0.68", "1.0.67", 1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%s,%s)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

// 测试版去查测试版通道；两条线互不升级
func TestCheckBetaChannel(t *testing.T) {
	var gotQuery string
	ver := "CS1.0.3"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		info := map[string]any{"version": ver, "url": "http://x/a.exe", "sha256": "ab", "size": 1}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"storage": map[string]any{"setup": info},
		})
	}))
	defer srv.Close()

	info, err := Check(srv.URL, ChannelStorage, EditionSetup, "CS1.0.2", time.Second)
	if err != nil || info == nil || info.Version != "CS1.0.3" {
		t.Fatalf("测试版应升到 CS1.0.3: %+v %v", info, err)
	}
	if gotQuery != "auth=1&channel=beta" {
		t.Fatalf("测试版应查 beta 通道，实际查询串 %q", gotQuery)
	}

	if info, _ := Check(srv.URL, ChannelStorage, EditionSetup, "CS1.0.3", time.Second); info != nil {
		t.Fatal("同版本不应升级")
	}
	if info, _ := Check(srv.URL, ChannelStorage, EditionSetup, "1.0.68", time.Second); info != nil {
		t.Fatal("正式版不能被升到测试版")
	}
	if gotQuery != "auth=1" {
		t.Fatalf("正式版不应带 channel 参数: %q", gotQuery)
	}
	ver = "1.0.99"
	if info, _ := Check(srv.URL, ChannelStorage, EditionSetup, "CS1.0.3", time.Second); info != nil {
		t.Fatal("测试版不能被升到正式版")
	}
}

// 远程打印走自己的 printer 项，不会拿到储存端/用户端的包
func TestCheckPrinterChannel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pack := func(v string) map[string]any {
			return map[string]any{"portable": map[string]any{"version": v, "url": "http://x/" + v + ".exe", "sha256": "ab", "size": 1}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"client":  pack("1.0.69"),
			"printer": pack("1.0.2"),
		})
	}))
	defer srv.Close()
	info, err := Check(srv.URL, ChannelPrinter, EditionPortable, "1.0.0", time.Second)
	if err != nil || info == nil || info.Version != "1.0.2" {
		t.Fatalf("应拿到远程打印 1.0.2: %+v %v", info, err)
	}
	if info, _ := Check(srv.URL, ChannelPrinter, EditionPortable, "1.0.2", time.Second); info != nil {
		t.Fatal("同版本不应升级")
	}
}
