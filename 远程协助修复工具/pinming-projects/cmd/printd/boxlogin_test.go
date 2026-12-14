//go:build paidprint && !windows

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"pinming-projects/internal/boxsso"
	"pinming-projects/internal/rprint"
)

type paidBoxTransport func(*http.Request) (*http.Response, error)

func (f paidBoxTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 两个构建角色都跑：通过真实账号入口测试自动登录、独立令牌、退出和手动恢复。
func TestPaidBoxLoginLifecycle(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("ProgramData", t.TempDir())
	if err := boxsso.SaveBoxToken("box-token"); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	handoffs := 0
	http.DefaultTransport = paidBoxTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "zero.kj1001.top" {
			t.Fatalf("unexpected host: %s", r.URL)
		}
		data := `{}`
		switch r.URL.Path {
		case "/api/box/handoff":
			handoffs++
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			key := "printer-paid"
			if rprint.PaidRole == "client" {
				key = "printer-paid-client"
			}
			if body["app"] != key || r.Header.Get("Authorization") != "Bearer box-token" {
				t.Fatalf("wrong handoff: %+v", body)
			}
			data = `{"token":"print-token","user":{"id":12,"username":"box-user"}}`
		case "/api/desktop/login":
			data = `{"token":"manual-token","user":{"id":12,"username":"box-user"}}`
		case "/api/desktop/me":
			if r.Header.Get("Authorization") == "Bearer box-token" {
				t.Fatal("printing must use its own token")
			}
			data = `{"user":{"id":12,"username":"box-user"}}`
		case "/api/print-billing/account":
			data = `{"balance":"8.00","remainder":"0.00","total":"8.00"}`
		case "/api/print-billing/share_access":
			data = `{"allowed":false,"message":"需要共享端使用权"}`
		case "/api/desktop/logout":
		default:
			t.Fatalf("unexpected request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"data":` + data + `}`)), Header: make(http.Header)}, nil
	})
	a := &App{}
	if v := a.PaidAccount(); !v.LoggedIn || v.Name != "box-user" || v.Balance != "8.00" || v.Error != "" {
		t.Fatalf("automatic account: %+v", v)
	}
	if rprint.PaidRole == "server" {
		if v := a.PaidAccount(); v.Share == nil || v.Share.Allowed {
			t.Fatalf("automatic login must still check sharing license: %+v", v)
		}
	}
	if s, err := rprint.LoadPaidSession(); err != nil || s.Token != "print-token" || s.User.ID != 12 {
		t.Fatalf("persisted session: %+v, %v", s, err)
	}
	a.PaidAccount()
	if handoffs != 1 {
		t.Fatalf("existing session was replaced: %d handoffs", handoffs)
	}
	if err := a.PaidLogout(); err != "" {
		t.Fatal(err)
	}
	if v := a.PaidAccount(); v.LoggedIn || handoffs != 1 || !boxsso.OptedOut(rprint.DataDir()) {
		t.Fatalf("logout automatically signed back in: %+v", v)
	}
	if boxsso.BoxToken() != "box-token" {
		t.Fatal("logging out of printing changed box login")
	}
	if v := a.PaidLogin("u@example.com", "password"); !v.LoggedIn || boxsso.OptedOut(rprint.DataDir()) {
		t.Fatalf("manual login did not restore opt in: %+v", v)
	}
	if err := rprint.SavePaidSession(nil); err != nil {
		t.Fatal(err)
	}
	boxsso.ClearBoxToken()
	if v := a.PaidAccount(); v.LoggedIn || handoffs != 1 {
		t.Fatalf("logged in without box: %+v", v)
	}
}
