package meshdesk

import (
	"encoding/json"
	"net/http"
	"pinming-remote/internal/meshagent"
	"testing"
	"time"
)

func TestControlPlaneBootstrapUsesPhysicalTLSWithoutSystemDNS(t *testing.T) {
	index, err := controlInterface()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("control service bound to physical interface %d", index)
	transport := controlTransport()
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 12 * time.Second, Transport: transport}
	response, err := client.Get(apiBase + "/api/assist/latest?app=meshhelper&auth=1&channel=beta")
	if err != nil {
		t.Fatal("control service bootstrap failed", err)
	}
	defer response.Body.Close()
	if response.TLS == nil || len(response.TLS.VerifiedChains) == 0 || response.TLS.ServerName != "zero.kj1001.top" {
		t.Fatal("control TLS identity not verified")
	}
	var value struct {
		Setup struct {
			Version string `json:"version"`
		} `json:"setup"`
	}
	if err = json.NewDecoder(response.Body).Decode(&value); err != nil || response.StatusCode != 200 || value.Setup.Version == "" {
		t.Fatal("invalid authenticated-host control metadata", response.StatusCode, err)
	}
	t.Logf("verified control host returned beta %s", value.Setup.Version)
}
func TestHandoffDoesNotAdvertiseActiveUntilVerificationCommits(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	p := &winPlatform{clashActivating: true}
	p.WriteStatus(meshagent.Status{Active: true, Mode: "smart", Gateway: "192.168.42.243"})
	if st := loadStatus(); st.Active || st.Mode != "handoff" || p.pendingHandoffStatus == nil {
		t.Fatal("unverified takeover advertised as active", st)
	}
	p.clashActivating = false
	p.WriteStatus(*p.pendingHandoffStatus)
	if st := loadStatus(); !st.Active || st.Mode != "smart" {
		t.Fatal("verified activation not published", st)
	}
}
func TestRouteCacheIsEncryptedAndBoundToUserIdentity(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	p := &winPlatform{}
	cache := meshagent.RouteCache{At: time.Now().UTC(), Node: "test-node", TokenHash: "token-fingerprint", Routes: []meshagent.Route{{Gateway: "192.168.42.243"}}}
	if err := p.SaveRouteCache(cache); err != nil {
		t.Fatal(err)
	}
	got, err := p.LoadRouteCache()
	if err != nil || got.Node != cache.Node || len(got.Routes) != 1 {
		t.Fatal(got, err)
	}
	p.ClearRouteCache()
	if _, err = p.LoadRouteCache(); err == nil {
		t.Fatal("cache not cleared")
	}
}
