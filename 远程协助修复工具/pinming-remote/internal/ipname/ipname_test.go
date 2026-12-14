package ipname

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testNwid = "1111111111000001"

func testServer(t *testing.T, wantToken string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/networks/"+testNwid+"/ip-names" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"success":false,"message":"拒绝访问"}`)
			return
		}
		fmt.Fprint(w, `{"success":true,"network_id":"`+testNwid+`","generated_at":"2026-08-28T14:00:00+08:00","count":2,`+
			`"ip_names":{"192.168.42.154":"示例成员甲电脑","192.168.42.120":"示例成员乙"}}`)
	}))
}

func TestLoadFromAPIAndCacheFallback(t *testing.T) {
	srv := testServer(t, "tok123456789012345678901234567890")
	defer srv.Close()
	cache := filepath.Join(t.TempDir(), "ip-names.json")

	// 在线拉取成功并落缓存
	r := Load(srv.URL, "tok123456789012345678901234567890", testNwid, cache, 2*time.Second)
	if len(r.Names) != 2 || r.Names["192.168.42.154"] != "示例成员甲电脑" {
		t.Fatalf("在线拉取结果不对: %+v", r.Names)
	}
	if r.Warn != "" {
		t.Fatalf("在线成功不该有 warn: %s", r.Warn)
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("缓存未落盘: %v", err)
	}

	// 面板不可达 → 用缓存兜底，并给出 warn
	r2 := Load("http://127.0.0.1:1", "tok123456789012345678901234567890", testNwid, cache, 500*time.Millisecond)
	if len(r2.Names) != 2 {
		t.Fatalf("断网未回退缓存: %+v", r2.Names)
	}
	if r2.Warn == "" {
		t.Fatal("断网应有 warn")
	}

	// 未配置 → 只读缓存
	r3 := Load("", "", "", cache, time.Second)
	if len(r3.Names) != 2 {
		t.Fatalf("未配置时应读缓存: %+v", r3.Names)
	}
}

func TestLoadTokenRejected(t *testing.T) {
	srv := testServer(t, "right")
	defer srv.Close()
	cache := filepath.Join(t.TempDir(), "ip-names.json")

	r := Load(srv.URL, "wrong", testNwid, cache, 2*time.Second)
	if len(r.Names) != 0 {
		t.Fatalf("错误令牌不该拿到数据: %+v", r.Names)
	}
	if r.Warn == "" {
		t.Fatal("错误令牌应有 warn")
	}
	if _, err := os.Stat(cache); err == nil {
		t.Fatal("失败不该写缓存")
	}
}

func TestLoadNothingConfigured(t *testing.T) {
	r := Load("", "", "", filepath.Join(t.TempDir(), "none.json"), time.Second)
	if r.Names == nil || len(r.Names) != 0 || r.Note != "" || r.Warn != "" {
		t.Fatalf("完全未配置应静默返回空: %+v", r)
	}
}
