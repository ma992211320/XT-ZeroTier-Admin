package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoginAnd401(t *testing.T) {
	cleared := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/login", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"token": "abc", "expires_at": "2099-01-01 00:00:00",
				"user": map[string]any{"id": 1, "username": "u", "email": "a@b.c", "role": "user", "balance": "1.00"},
			},
		})
	})
	mux.HandleFunc("/api/desktop/me", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "TOKEN_INVALID", "message": "未登录或令牌无效"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New(srv.URL)
	c.On401 = func() { cleared = true }
	s, err := c.Login("a@b.c", "pw", "pc", "storaged")
	if err != nil || s.Token != "abc" || s.User.Username != "u" {
		t.Fatalf("login: %+v %v", s, err)
	}
	if _, err := c.Me("bad"); err == nil || !IsTokenInvalid(err) || !cleared {
		t.Fatalf("me 401: err=%v cleared=%v", err, cleared)
	}
}

func TestIssueWebTicket(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/web-ticket", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "TOKEN_INVALID", "message": "未登录"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"ticket": "aa", "expires_in": 90, "path": "/sso/web?ticket=aa",
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL)
	tkt, err := c.IssueWebTicket("tok")
	if err != nil || tkt == nil || tkt.Path != "/sso/web?ticket=aa" {
		t.Fatalf("web-ticket: %+v %v", tkt, err)
	}
}

func TestBindAndUnbindNode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/nodes/bind", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "TOKEN_INVALID", "message": "未登录"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"bound": true, "zerotier_id": "abcdef0123",
				"zerotier_ids": []string{"abcdef0123", "0123456789"},
			},
		})
	})
	mux.HandleFunc("/api/desktop/nodes/unbind", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"bound": false}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL)
	bound, zt, err := c.BindNode("tok", "abcdef0123", "PC")
	if err != nil || !bound || zt != "abcdef0123" {
		t.Fatalf("bind: bound=%v zt=%s err=%v", bound, zt, err)
	}
	if err := c.UnbindNode("tok", "0123456789"); err != nil {
		t.Fatalf("unbind: %v", err)
	}
}

func TestNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := New(srv.URL)
	_, err := c.Login("a", "b", "d", "storaged")
	if !IsNotFound(err) {
		t.Fatalf("404 应识别为服务端未升级: %v", err)
	}
}

func TestPurchaseDuplicate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/purchase", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": false, "code": "DUPLICATE_REQUEST", "message": "该请求已处理",
			"data": map[string]any{"order_id": 9, "network_id": "1111111111000001", "type": "network"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL)
	r, err := c.Purchase("t", "11111111-1111-1111-1111-111111111111", 1, "网", "", 0)
	if err != nil || r == nil || r.NetworkID != "1111111111000001" {
		t.Fatalf("幂等应返回原订单: %+v %v", r, err)
	}
}

func TestStoragedLicenseAPIs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/software/license", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "TOKEN_INVALID"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"purchased": true, "usable": true, "bound": true,
				"daily_code": "7K3M-2Q9P", "expires_at": "2099-01-01 00:00:00",
			},
		})
	})
	mux.HandleFunc("/api/desktop/software/activate", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"refresh_token": "ab",
				"ticket":        map[string]any{"install_id": "aa", "daily_code": "7K3M-2Q9P", "exp": 1},
				"license":       map[string]any{"purchased": true, "bound": true, "daily_code": "7K3M-2Q9P"},
			},
		})
	})
	mux.HandleFunc("/api/desktop/software/ticket", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "data": map[string]any{"ticket": map[string]any{"install_id": "aa", "exp": 2}},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL)
	info, err := c.StoragedLicense("tok")
	if err != nil || info == nil || info.DailyCode != "7K3M-2Q9P" {
		t.Fatalf("license: %+v %v", info, err)
	}
	act, err := c.ActivateStoraged("tok", "aa", "PC")
	if err != nil || act == nil || act.RefreshToken != "ab" {
		t.Fatalf("activate: %+v %v", act, err)
	}
	tk, err := c.RenewStoragedTicket("aa", "ab")
	if err != nil || tk == nil || tk.Exp != 2 {
		t.Fatalf("ticket: %+v %v", tk, err)
	}
}

func TestReportZeroTier(t *testing.T) {
	var gotAddr string
	var gotNets []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/session/zerotier", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "TOKEN_INVALID"})
			return
		}
		var body struct {
			Address string   `json:"zerotier_address"`
			Nwids   []string `json:"zerotier_nwids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotAddr = body.Address
		gotNets = body.Nwids
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := New(srv.URL).ReportZeroTier("tok", "22AA22AA22", []string{"1111111111000001"}); err != nil {
		t.Fatal(err)
	}
	if gotAddr != "22aa22aa22" || len(gotNets) != 1 || gotNets[0] != "1111111111000001" {
		t.Fatalf("上报内容不对: %s %v", gotAddr, gotNets)
	}
}

func TestAclSync(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/desktop/software/acl-sync", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["install_id"] != "aa" || body["refresh_token"] != "bb" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "TOKEN_INVALID"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"acl_synced_at": "2026-09-18 20:00:00",
				"commands": []map[string]any{
					{"id": 3, "device_id": "dev-1", "action": "approve", "payload": map[string]any{"perms": map[string]any{}}},
				},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := New(srv.URL).AclSync("aa", "bb", nil, nil, nil, nil)
	if err != nil || res == nil || len(res.Commands) != 1 || res.Commands[0].Action != "approve" {
		t.Fatalf("acl-sync: %+v %v", res, err)
	}
}

// 同步时带上储存端版本和远程更新结果；网站点了远程更新时收到 update_now。
func TestAclSyncWithVersionAndUpdateNow(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"commands": []any{}, "update_now": true}})
	}))
	defer srv.Close()
	dev := []AclDeviceSnap{{ID: "d1", ClientVersion: "CS1.0.17"}}
	res, err := New(srv.URL).AclSyncWith("aa", "bb", nil, dev, nil, nil, map[string]any{"storage_version": "CS1.0.17", "update_note": "已是最新"})
	if err != nil || res == nil || !res.UpdateNow {
		t.Fatalf("应收到 update_now：%+v %v", res, err)
	}
	if got["storage_version"] != "CS1.0.17" || got["update_note"] != "已是最新" {
		t.Fatalf("没带上版本：%v", got)
	}
	if d := got["devices"].([]any)[0].(map[string]any); d["client_version"] != "CS1.0.17" {
		t.Fatalf("没带上用户端版本：%v", d)
	}
}
