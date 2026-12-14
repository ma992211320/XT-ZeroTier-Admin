package meshdesk

import (
	"os"
	"path/filepath"
	"pinming-remote/internal/meshclash"
	"pinming-remote/internal/meshrule"
	"strings"
	"testing"
	"time"
)

func TestCorruptPolicyCannotClearPersistentGuard(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	os.MkdirAll(dataDir(), 0700)
	os.WriteFile(rulesPath(), []byte(`{"applications":`), 0600)
	p := &winPlatform{core: &coreRunner{}, guardSignature: []byte("installed")}
	if err := p.syncProtection(); err == nil || !strings.Contains(err.Error(), "损坏") {
		t.Fatal("corrupt policy did not stop guard update", err)
	}
	if string(p.guardSignature) != "installed" {
		t.Fatal("guard state overwritten")
	}
}

func TestPreflightRejectsMissingInvalidFutureOrStaleProtection(t *testing.T) {
	settings := meshrule.Settings{Applications: []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}}
	st := protectionStatus{Enabled: true, Armed: true, Applications: settings.Applications}
	for _, stamp := range []string{"", "bad-date", time.Now().Add(-91 * time.Second).Format(time.RFC3339), time.Now().Add(time.Hour).Format(time.RFC3339)} {
		st.UpdatedAt = stamp
		if protectionConfirmed(settings, st) {
			t.Fatal("unverified protection accepted", stamp)
		}
	}
	st.UpdatedAt = time.Now().Format(time.RFC3339)
	if !protectionConfirmed(settings, st) {
		t.Fatal("fresh matching status rejected")
	}
	st.Error = "policy failed"
	if protectionConfirmed(settings, st) {
		t.Fatal("failed status accepted")
	}
}

func TestBrowserObservationInvalidatedOnRouteOrPolicyChange(t *testing.T) {
	st := routeStatus{Gateway: "192.168.42.1", NetworkID: "net", Since: "one"}
	settings := meshrule.Settings{Applications: []meshrule.ApplicationPolicy{{ID: "claude", Paths: []string{`C:\Tools\claude.exe`}}}}
	original := browserContext(st, settings)
	st.Since = "two"
	if browserContext(st, settings) == original {
		t.Fatal("reconnected route reused observation")
	}
	st.Since = "one"
	settings.Applications[0].Paths[0] = `C:\Tools\other.exe`
	if browserContext(st, settings) == original {
		t.Fatal("different policy reused observation")
	}
}

func TestMissingEnabledPolicyCannotClearPersistentGuard(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	writeJSON(filepath.Join(dataDir(), "protection-status.json"), protectionStatus{Enabled: true, Armed: true})
	p := &winPlatform{core: &coreRunner{}}
	if err := p.syncProtection(); err == nil || !strings.Contains(err.Error(), "缺失") {
		t.Fatal(err)
	}
}

func TestMissingIndependentDNSPolicyCannotClearGuard(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	writeJSON(filepath.Join(dataDir(), "protection-status.json"), protectionStatus{DNSRequested: true})
	p := &winPlatform{core: &coreRunner{}}
	if err := p.syncProtection(); err == nil || !strings.Contains(err.Error(), "缺失") {
		t.Fatal(err)
	}
}
func TestCoreRoutingForIndependentDNS(t *testing.T) {
	p := &winPlatform{}
	for _, mode := range []string{meshrule.ModeGlobal, meshrule.ModeSmart, meshrule.ModeList} {
		st := meshrule.Settings{Mode: mode, DNSProtection: true}
		actual := p.CoreRules(st)
		expected := mode
		if mode == meshrule.ModeGlobal {
			expected = meshrule.ModeGlobalDNS
		}
		if actual.Mode != expected || !actual.DNSProtection {
			t.Fatal(actual)
		}
	}
	if got := p.CoreRules(meshrule.Settings{Mode: meshrule.ModeGlobal}); got.Mode != meshrule.ModeGlobal {
		t.Fatal(got)
	}
}

func TestCorruptPolicyPreventsClashArbitrationBeforeAnySideEffect(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	os.MkdirAll(dataDir(), 0700)
	os.WriteFile(rulesPath(), []byte(`{"applications":`), 0600)
	p := &winPlatform{core: &coreRunner{}}
	handled, err := p.syncClash()
	if !handled || err == nil {
		t.Fatal("corrupt policy reached external network arbitration", handled, err)
	}
}
func TestProxyOwnershipRequiresEveryEndpointToBelongToClash(t *testing.T) {
	for _, server := range []string{"127.0.0.1:7897", "http=127.0.0.1:7897;https=localhost:7897"} {
		if !proxyUsesClash(meshclash.ProxyState{Enabled: true, Server: server}, 7897) {
			t.Fatal(server)
		}
	}
	for _, server := range []string{"127.0.0.1:7890", "remote.example:7897", "http=127.0.0.1:7897;https=other:7897", ""} {
		if proxyUsesClash(meshclash.ProxyState{Enabled: true, Server: server}, 7897) {
			t.Fatal("unrelated proxy changed", server)
		}
	}
}
