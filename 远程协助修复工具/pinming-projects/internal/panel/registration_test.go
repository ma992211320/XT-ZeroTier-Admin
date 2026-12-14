package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistrationEmailProofAndBothProducts(t *testing.T) {
	token := strings.Repeat("a", 64)
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "" {
			t.Error("registration must use the anonymous verified-email API")
		}
		switch r.URL.Path {
		case "/api/desktop/register-code":
			if body["email"] != "new@example.test" {
				t.Errorf("wrong verification email: %#v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"verification_token": token, "retry_after": 60, "message": "已发送"}})
		case "/api/desktop/register":
			if body["email_code"] != "012345" || body["verification_token"] != token || body["account_type"] != "company" || body["company_name"] != "测试公司" || body["invite_ref"] != "invite-test" {
				t.Errorf("registration fields lost: %#v", body)
			}
			if body["product"] != "client" && body["product"] != "storaged" {
				t.Errorf("wrong product: %s", body["product"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"token": "fake-session"}})
		default:
			t.Error("unexpected registration endpoint: " + r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	for _, proof := range [][2]string{{"", ""}, {"12345", token}, {"abcdef", token}, {"012345", "bad"}} {
		if _, err := c.Register("测试用户", "new@example.test", "password-test", "password-test", "", "PC", "client", "personal", "", proof[0], proof[1]); err == nil {
			t.Fatal("registration without verification proof accepted")
		}
	}
	if requests != 0 {
		t.Fatal("incomplete proof reached the registration endpoint")
	}
	code := c.RegistrationEmailCode(" new@example.test ", "")
	if code.Error != "" || code.VerificationToken != token || code.RetryAfter != 60 {
		t.Fatalf("verification response lost: %#v", code)
	}
	for _, product := range []string{"client", "storaged"} {
		if _, err := c.Register("测试用户", "new@example.test", "password-test", "password-test", "invite-test", "PC", product, "company", "测试公司", "012345", token); err != nil {
			t.Fatal(err)
		}
	}
	if requests != 3 {
		t.Fatalf("unexpected registration requests: %d", requests)
	}
}

func TestRegistrationEmailResendAndMalformedReply(t *testing.T) {
	var received string
	malformed := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		received = body["verification_token"]
		if malformed {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"verification_token": "invalid"}})
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "EMAIL_VERIFICATION_REQUIRED", "message": "请稍后再获取", "data": map[string]any{"retry_after": 47}})
	}))
	defer srv.Close()
	c := New(srv.URL)
	token := strings.Repeat("b", 64)
	r := c.RegistrationEmailCode("new@example.test", token)
	if received != token || r.Error != "请稍后再获取" || r.RetryAfter != 47 || r.VerificationToken != "" {
		t.Fatalf("resend restriction lost: %#v", r)
	}
	malformed = true
	if r := c.RegistrationEmailCode("new@example.test", ""); r.Error == "" || r.VerificationToken != "" {
		t.Fatal("malformed verification response accepted")
	}
}
