package boxsso

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandoff(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	var gotAuth, gotApp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		gotApp = b["app"]
		if gotAuth != "Bearer boxtoken" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"ok":false,"code":"TOKEN_INVALID","message":"x"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":{"token":"apptoken","expires_at":"2027-01-01","user":{"username":"u"}}}`))
	}))
	defer srv.Close()

	if s, err := Handoff(srv.URL, "lockhelper", "", ""); s != nil || err != nil {
		t.Fatalf("未登录盒子应返回 nil,nil：%v %v", s, err)
	}
	if err := SaveBoxToken("boxtoken"); err != nil {
		t.Fatal(err)
	}
	s, err := Handoff(srv.URL, "lockhelper", "UA", "PC")
	if err != nil || s == nil || s.Token != "apptoken" || gotApp != "lockhelper" {
		t.Fatalf("换令牌失败：%+v %v %s", s, err, gotApp)
	}
	_ = SaveBoxToken("expired")
	if s, err := Handoff(srv.URL, "lockhelper", "", ""); s != nil || err != nil {
		t.Fatalf("盒子令牌过期应当作没登录：%v %v", s, err)
	}
	ClearBoxToken()
	if BoxToken() != "" {
		t.Fatal("清除后还能读到")
	}

	dir := t.TempDir()
	if OptedOut(dir) {
		t.Fatal("默认不应退出")
	}
	OptOut(dir)
	if !OptedOut(dir) {
		t.Fatal("OptOut 无效")
	}
	OptIn(dir)
	if OptedOut(dir) {
		t.Fatal("OptIn 无效")
	}
}
