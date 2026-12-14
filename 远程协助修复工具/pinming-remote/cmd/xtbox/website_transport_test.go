package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
)

type websiteRoundTripFunc func(*http.Request) (*http.Response, error)

func (f websiteRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestWebsiteTransportFallback(t *testing.T) {
	failure := errors.New("first path unavailable")
	tests := []struct {
		name, method, target string
		connected, retry     bool
	}{
		{"read after connection failure", http.MethodGet, apiBase + "/api/box/profile", true, true},
		{"login before connection", http.MethodPost, apiBase + "/api/desktop/login", false, true},
		{"write after connection", http.MethodPost, apiBase + "/api/box/membership/buy", true, false},
		{"different origin", http.MethodGet, "https://other.example/api/box/profile", false, false},
		{"different port", http.MethodGet, "https://zero.kj1001.top:8443/api/box/profile", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(tt.method, tt.target, strings.NewReader("example"))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer test-token")
			var attempts int
			transport := websiteTransport{
				host: "zero.kj1001.top",
				primary: websiteRoundTripFunc(func(r *http.Request) (*http.Response, error) {
					if tt.connected {
						httptrace.ContextClientTrace(r.Context()).GotConn(httptrace.GotConnInfo{})
					}
					r.Body.Close()
					return nil, failure
				}),
				fallback: websiteRoundTripFunc(func(r *http.Request) (*http.Response, error) {
					attempts++
					body, err := io.ReadAll(r.Body)
					r.Body.Close()
					if err != nil || string(body) != "example" || r.Header.Get("Authorization") != "Bearer test-token" {
						t.Fatalf("fallback request mismatch")
					}
					return &http.Response{StatusCode: http.StatusOK}, nil
				}),
			}
			resp, err := transport.RoundTrip(req)
			if tt.retry {
				if attempts != 1 || err != nil || resp.StatusCode != http.StatusOK {
					t.Fatalf("expected successful fallback, attempts=%d err=%v", attempts, err)
				}
			} else if attempts != 0 || !errors.Is(err, failure) {
				t.Fatalf("unexpected fallback or lost original error")
			}
		})
	}
}

func TestWebsiteDestination(t *testing.T) {
	for _, want := range []string{"/user/membership", "/user/platform-mall?t=tools&app=xtbox"} {
		if got := websiteDestination(want); got != want {
			t.Errorf("websiteDestination(%q) = %q", want, got)
		}
	}
	for _, blocked := range []string{"//external.example/user/membership", "/admin/dashboard", "/user/membership?next=https://external.example"} {
		if got := websiteDestination(blocked); got != "" {
			t.Errorf("websiteDestination(%q) unexpectedly allowed %q", blocked, got)
		}
	}
}
