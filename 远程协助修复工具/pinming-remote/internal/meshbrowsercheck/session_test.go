package meshbrowsercheck

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionRejectsForeignHostOriginAndMissingToken(t *testing.T) {
	s := &Session{}
	h := s.handler("127.0.0.1:1234", "secret", "KR")
	for _, tc := range []struct {
		method, path, host, origin string
		status                     int
	}{
		{"GET", "/secret/", "evil.invalid", "", 403},
		{"GET", "/missing/", "127.0.0.1:1234", "", 404},
		{"POST", "/secret/result", "127.0.0.1:1234", "http://evil.invalid", 403},
		{"POST", "/secret/result", "127.0.0.1:1234", "http://127.0.0.1:1234", 204},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, strings.NewReader(`{"timeZone":"Asia/Shanghai","iceState":"timeout"}`))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(tc, w.Code)
		}
	}
	if s.Report() == nil || s.Report().UpdatedAt == "" || s.Report().ICEState != "timeout" {
		t.Fatal(s.Report())
	}
}

func TestPageEscapesCountryAndHasNoExternalScript(t *testing.T) {
	s := &Session{}
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/secret/", nil)
	w := httptest.NewRecorder()
	s.handler("127.0.0.1:1234", "secret", `</script><script>alert(1)</script>`).ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), `</script><script>alert`) || strings.Contains(w.Body.String(), "COUNTRY_JSON") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("unsafe page")
	}
}
