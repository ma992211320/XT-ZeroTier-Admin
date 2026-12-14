package access

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestProtocol(t *testing.T) {
	c := Client{Base: "https://example.test", Token: "device-session", HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/assist/access/status" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer device-session" {
			t.Fatalf("unexpected request: %v", r)
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"device_secret":"secret"`) {
			t.Fatal("missing device proof")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"data":{"valid":true,"access_type":"employee"}}`))}, nil
	})}}
	var s Status
	if err := c.Call("status", map[string]string{"device_secret": "secret"}, &s); err != nil || !s.Valid || s.AccessType != "employee" {
		t.Fatalf("%+v %v", s, err)
	}
}
func TestRejectsInsecureAndExpired(t *testing.T) {
	if err := (Client{Base: "http://example.test"}).Call("login", nil, nil); err == nil {
		t.Fatal("accepted plaintext credentials")
	}
	c := Client{Base: "https://example.test", HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(`{"ok":false,"code":"LOGIN_REQUIRED","message":"登录已过期"}`))}, nil
	})}}
	err := c.Call("status", nil, nil)
	e, ok := err.(*Error)
	if !ok || e.Code != "LOGIN_REQUIRED" {
		t.Fatalf("%v", err)
	}
}
