package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProjectsManualRequiresAuthorizedNetwork(t *testing.T) {
	var networks []networkItem
	handler := projectsManualHandler(func() bool { return hasProjectsManualNetwork(networks) })
	for _, tt := range []struct {
		name     string
		networks []networkItem
		want     int
	}{
		{name: "not joined", want: http.StatusForbidden},
		{name: "other network", networks: []networkItem{{ID: "0123456789abcdef", Status: "OK"}}, want: http.StatusForbidden},
		{name: "awaiting approval", networks: []networkItem{{ID: projectsManualNetworkID, Status: "ACCESS_DENIED"}}, want: http.StatusForbidden},
		{name: "approved", networks: []networkItem{{ID: strings.ToUpper(projectsManualNetworkID), Status: "OK"}}, want: http.StatusOK},
		{name: "paused but still approved", networks: []networkItem{{ID: projectsManualNetworkID, Status: "OK", Paused: true}}, want: http.StatusOK},
		{name: "after removal", want: http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			networks = tt.networks
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/projects-manual.html", nil))
			if response.Code != tt.want {
				t.Fatalf("status = %d, want %d", response.Code, tt.want)
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("manual response passed without a no-store header")
			}
			if got := strings.Contains(response.Body.String(), projectsManualNetworkID); got != (tt.want == http.StatusOK) {
				t.Fatalf("manual content exposed = %t for status %d", got, tt.want)
			}
		})
	}
}
