// Package meshbrowsercheck serves a short-lived local diagnostic page to the
// user's selected, protected browser. WebView observations are never substituted.
package meshbrowsercheck

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"pinming-remote/internal/meshpreflight"
)

//go:embed page.html
var page string

type Report struct {
	TimeZone   string                `json:"timeZone"`
	Languages  []string              `json:"languages"`
	UserAgent  string                `json:"userAgent"`
	Webdriver  bool                  `json:"webdriver"`
	Traces     []meshpreflight.Trace `json:"traces"`
	IPv4       string                `json:"ipv4"`
	IPv6       string                `json:"ipv6"`
	Candidates []string              `json:"candidates"`
	ICEState   string                `json:"iceState"`
	UpdatedAt  string                `json:"updatedAt"`
}

type Session struct {
	URL         string
	BrowserPath string
	Gateway     string
	Context     string
	server      *http.Server
	mu          sync.Mutex
	report      *Report
	timer       *time.Timer
}

func Start(browser, gateway, country string) (*Session, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	random := make([]byte, 32)
	if _, err = rand.Read(random); err != nil {
		listener.Close()
		return nil, err
	}
	token := hex.EncodeToString(random)
	s := &Session{BrowserPath: browser, Gateway: gateway, URL: "http://" + listener.Addr().String() + "/" + token + "/"}
	s.server = &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	s.server.Handler = s.handler(listener.Addr().String(), token, country)
	s.timer = time.AfterFunc(5*time.Minute, func() { s.server.Close() })
	go s.server.Serve(listener)
	return s, nil
}

func (s *Session) Close() {
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.server != nil {
		s.server.Close()
	}
}
func (s *Session) Report() *Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.report == nil {
		return nil
	}
	// Copy nested data, too: callers cannot mutate the shared observation.
	raw, _ := json.Marshal(s.report)
	var result Report
	_ = json.Unmarshal(raw, &result)
	return &result
}

func (s *Session) handler(host, token, country string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+token+"'; style-src 'unsafe-inline'; connect-src 'self' https://claude.ai https://api.anthropic.com https://platform.claude.com https://api4.ipify.org https://api6.ipify.org; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Host != host {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		base := "/" + token + "/"
		if r.URL.Path == base && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			encoded, _ := json.Marshal(country)
			body := strings.ReplaceAll(page, "NONCE_TOKEN", token)
			body = strings.ReplaceAll(body, "COUNTRY_JSON", string(encoded))
			fmt.Fprint(w, body)
			return
		}
		if r.URL.Path != base+"result" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Origin") != "http://"+host || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		var report Report
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&report); err != nil || len(report.Candidates) > 64 || len(report.Traces) > 3 || len(report.Languages) > 32 {
			http.Error(w, "invalid report", http.StatusBadRequest)
			return
		}
		report.UpdatedAt = time.Now().Format(time.RFC3339)
		s.mu.Lock()
		s.report = &report
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
}
