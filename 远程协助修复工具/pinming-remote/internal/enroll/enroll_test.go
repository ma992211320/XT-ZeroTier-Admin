package enroll

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSubmitOK(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"node_id":"abcdef1234","name":"张三","name_saved":true,"authorized":false,"message":"已登记，等待管理员授权"}`))
	}))
	defer srv.Close()

	r, err := Submit(srv.URL+"/", "tok123", "1111111111000001", "ABCDEF1234", " 张三 ", 3*time.Second)
	if err != nil {
		t.Fatalf("登记失败: %v", err)
	}
	if gotAuth != "Bearer tok123" {
		t.Fatalf("令牌头不对: %s", gotAuth)
	}
	if gotPath != "/api/networks/1111111111000001/enroll" {
		t.Fatalf("路径不对（网络 ID 应转小写）: %s", gotPath)
	}
	if gotBody["node_id"] != "abcdef1234" || gotBody["name"] != "张三" {
		t.Fatalf("请求体不对: %+v", gotBody)
	}
	if !r.NameSaved || r.Authorized {
		t.Fatalf("返回解析不对: %+v", r)
	}
}

func TestSubmitNotJoinedMapsToSentinel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"success":false,"code":"not_joined","message":"控制器还没看到该节点"}`))
	}))
	defer srv.Close()

	if _, err := Submit(srv.URL, "tok", "1111111111000001", "abcdef1234", "张三", 3*time.Second); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("应返回 ErrNotJoined，得到 %v", err)
	}
}

func TestSubmitRejectedByServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"message":"拒绝访问"}`))
	}))
	defer srv.Close()

	_, err := Submit(srv.URL, "tok", "1111111111000001", "abcdef1234", "张三", 3*time.Second)
	if err == nil || err.Error() != "拒绝访问" {
		t.Fatalf("应把服务端消息透出，得到 %v", err)
	}
}

func TestSubmitValidatesInput(t *testing.T) {
	cases := []struct{ base, token, nwid, node, name string }{
		{"", "tok", "1111111111000001", "abcdef1234", "张三"},
		{"https://x", "", "1111111111000001", "abcdef1234", "张三"},
		{"https://x", "tok", "", "abcdef1234", "张三"},
		{"https://x", "tok", "1111111111000001", "", "张三"},
		{"https://x", "tok", "1111111111000001", "abcdef1234", "   "},
	}
	for _, c := range cases {
		if _, err := Submit(c.base, c.token, c.nwid, c.node, c.name, time.Second); err == nil {
			t.Fatalf("%+v 应校验失败", c)
		}
	}
}
