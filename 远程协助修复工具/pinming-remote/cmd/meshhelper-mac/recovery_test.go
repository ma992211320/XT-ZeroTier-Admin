package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"pinming-remote/internal/meshagent"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExitSwitchOnSameInterfaceChangesCoreSignature(t *testing.T) {
	a := meshagent.Route{Gateway: "192.168.43.191", NetworkID: "1111111111000002"}
	b := a
	b.Gateway = "192.168.43.243"
	if coreSignature([]byte("same interface config"), a) == coreSignature([]byte("same interface config"), b) {
		t.Fatal("switching exit on the same interface must rebuild the scoped default route")
	}
}

func TestRecoveryRestoresAutomaticAndCustomDNSWithoutOverwritingUser(t *testing.T) {
	for _, tc := range []struct {
		name, current string
		saved         []string
		want          []string
	}{
		{"automatic", "127.0.0.1", nil, []string{"-setdnsservers", "Wi-Fi", "Empty"}},
		{"custom", "127.0.0.1", []string{"192.168.9.1", "1.1.1.1"}, []string{"-setdnsservers", "Wi-Fi", "192.168.9.1", "1.1.1.1"}},
		{"user-changed", "8.8.8.8", []string{"192.168.9.1"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldHome, oldCommand := home, command
			home = t.TempDir()
			defer func() { home = oldHome; command = oldCommand }()
			if e := writeJSON(leasePath(), networkLease{Service: "Wi-Fi", DNS: tc.saved, DNSChanged: true}); e != nil {
				t.Fatal(e)
			}
			var got []string
			command = func(_ time.Duration, bin string, args ...string) (string, error) {
				if filepath.Base(bin) == "networksetup" && args[0] == "-getdnsservers" {
					return tc.current, nil
				}
				if filepath.Base(bin) == "networksetup" && args[0] == "-setdnsservers" {
					got = append([]string(nil), args...)
				}
				return "", nil
			}
			if e := recoverNetwork(); e != nil {
				t.Fatal(e)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("restored %v; want %v", got, tc.want)
			}
			if _, e := os.Stat(leasePath()); !os.IsNotExist(e) {
				t.Fatal("completed lease should be removed")
			}
		})
	}
}

func TestFailedRecoveryRetainsJournalAndNeverDeletesForeignRoute(t *testing.T) {
	oldHome, oldCommand := home, command
	home = t.TempDir()
	defer func() { home = oldHome; command = oldCommand }()
	lease := networkLease{Service: "Wi-Fi", DNSChanged: true, ScopedAdded: true, ExitInterface: "feth100", Gateway: "192.168.43.191"}
	_ = writeJSON(leasePath(), lease)
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		if strings.Contains(bin, "networksetup") {
			return "", errors.New("simulated DNS failure")
		}
		return "", nil
	}
	if e := recoverNetwork(); e == nil {
		t.Fatal("DNS failure must surface")
	}
	if _, e := os.Stat(leasePath()); e != nil {
		t.Fatal("must retain journal for retry")
	}
	lease.DNSChanged = false
	_ = writeJSON(leasePath(), lease)
	command = func(_ time.Duration, bin string, args ...string) (string, error) {
		if strings.Contains(bin, "route") {
			if args[1] == "delete" {
				t.Fatal("foreign scoped route was deleted")
			}
			return "gateway: 192.168.43.243\ninterface: feth100", nil
		}
		return "", nil
	}
	if e := recoverNetwork(); e != nil {
		t.Fatal(e)
	}
}

func TestLocalUIRejectsCrossOriginRequestsAndRebinding(t *testing.T) {
	u := uiServer{host: "127.0.0.1:12345", token: "a-secret-nonce"}
	for _, tc := range []struct{ host, token, origin string }{
		{"evil.example", "a-secret-nonce", ""}, {"127.0.0.1:12345", "", ""}, {"127.0.0.1:12345", "a-secret-nonce", "https://evil.example"},
	} {
		for _, endpoint := range []string{"/api/install", "/api/update/start", "/api/update/check", "/api/update/status"} {
			r := httptest.NewRequest(http.MethodPost, "http://"+tc.host+endpoint, strings.NewReader("{}"))
			r.Header.Set("X-XTMesh-Token", tc.token)
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			u.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatalf("accepted request: %+v, code %d", tc, w.Code)
			}
		}
	}
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:12345/", nil)
	w := httptest.NewRecorder()
	u.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), u.token) {
		t.Fatal("public UI must not expose the nonce")
	}
}
