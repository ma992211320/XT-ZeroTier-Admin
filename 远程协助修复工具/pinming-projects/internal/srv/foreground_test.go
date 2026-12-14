package srv

import (
	"net/http"
	"net/http/httptest"
	"pinming-projects/internal/store"
	"testing"
)

func TestForegroundTracksAuthenticatedProjectRequest(t *testing.T) {
	active := 0
	s := &Server{adminToken: "fixture", onForeground: func() func() { active++; return func() { active-- } }}
	visited := 0
	handler := s.auth(func(w http.ResponseWriter, r *http.Request, d *store.Device) {
		visited++
		if active != 1 {
			t.Error("foreground not active while serving project")
		}
	})
	req := httptest.NewRequest("GET", "/api/files", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if visited != 0 || active != 0 {
		t.Fatal("unapproved request changed foreground state")
	}
	req.Header.Set("Authorization", "Bearer fixture")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if visited != 1 || active != 0 {
		t.Fatal("foreground state not released")
	}
	req = httptest.NewRequest("GET", "/api/me", nil)
	done := s.foreground(req)
	defer done()
	if active != 0 {
		t.Fatal("idle polling must not throttle")
	}
}
