package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReportProjectConnectionDiagnostics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/desktop/project-connection-diagnostics" {
			t.Errorf("意外请求 %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer website-token" {
			t.Error("没有附带网站登录令牌")
		}
		var batch struct {
			Records []json.RawMessage `json:"records"`
		}
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil || len(batch.Records) != 1 || string(batch.Records[0]) != `{"ok":true}` {
			t.Errorf("诊断请求体错误 %s (%v)", batch.Records, err)
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":{"accepted":1}}`))
	}))
	defer srv.Close()
	if err := New(srv.URL).ReportProjectConnectionDiagnostics("website-token", []json.RawMessage{json.RawMessage(`{"ok":true}`)}); err != nil {
		t.Fatal(err)
	}
}

func TestReportProjectConnectionDiagnosticsDoesNotFollowRedirectOrClearLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/project-connection-diagnostics" {
			t.Error("诊断请求跟随了重定向")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c := New(srv.URL)
	if err := c.ReportProjectConnectionDiagnostics("token", nil); err == nil {
		t.Fatal("重定向不应视为已提交")
	}
	unauthorized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"code":"TOKEN_INVALID"}`))
	}))
	defer unauthorized.Close()
	c = New(unauthorized.URL)
	c.On401 = func() { t.Fatal("后台诊断请求不应清除登录状态") }
	if err := c.ReportProjectConnectionDiagnostics("token", nil); !IsTokenInvalid(err) {
		t.Fatalf("401 类别错误 %v", err)
	}
}
