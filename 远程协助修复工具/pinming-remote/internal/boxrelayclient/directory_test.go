package boxrelayclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testLocal = Local{Network: "123456789a000001", Node: "123456789a", IP: netip.MustParseAddr("192.0.2.11"), IfIndex: 3}

func TestTLSDirectory(t *testing.T) {
	pub, identity, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	identityBytes := []byte(testLocal.Node + ":0:" + strings.Repeat("11", 32) + hex.EncodeToString(pub) + ":" + strings.Repeat("22", 32) + hex.EncodeToString(identity.Seed()))
	key := bytes.Repeat([]byte{3}, 32)
	challenge := strings.Repeat("a", 104)
	token := strings.Repeat("b", 64)
	const clock = 123456
	var posted []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Method != "POST" {
			t.Error("unencrypted exchange")
			return
		}
		var m map[string]string
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
			return
		}
		path := r.URL.Path
		posted = append(posted, path)
		if m["network_id"] != testLocal.Network || m["node_id"] != testLocal.Node {
			t.Error("membership context missing")
			return
		}
		switch path {
		case "/api/box/relay/challenge":
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]string{"challenge": challenge}})
		case "/api/box/relay/exchange":
			msg := strings.Join([]string{"XTBOX-RELAY-1", m["network_id"], m["node_id"], m["ip"], m["public_key"], m["challenge"]}, "\n")
			h := sha512.Sum512([]byte(msg))
			s, e := hex.DecodeString(m["signature"])
			if e != nil || len(s) != 96 || !bytes.Equal(s[64:], h[:32]) || !ed25519.Verify(pub, h[:32], s[:64]) {
				t.Error("bad membership proof")
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"server_time": clock, "expires_at": clock + 90, "token": token, "members": []map[string]string{{"node_id": testLocal.Node, "ip": testLocal.IP.String(), "public_key": hex.EncodeToString(key), "expires_at": "123501"}}}})
		default:
			t.Errorf("unexpected request %s", path)
		}
	}))
	defer server.Close()
	start := time.Now()
	r, err := register(context.Background(), testLocal, key, server.Client(), server.URL, func(l Local, msg []byte) (string, error) { return signIdentity(identityBytes, l.Node, msg) })
	if err != nil {
		t.Fatal(err)
	}
	if len(posted) != 2 || len(r.Members) != 1 || r.Token != token || r.Expires.Before(start.Add(45*time.Second)) || r.Expires.After(time.Now().Add(45*time.Second)) || !r.Expires.Equal(r.Members[0].Expires) {
		t.Fatalf("incorrect local monotonic lease")
	}
}

func TestDirectoryRejectsRedirectHTTPAndDenied(t *testing.T) {
	received := 0
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { received++ }))
	defer other.Close()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "denied") {
			w.WriteHeader(403)
			return
		}
		http.Redirect(w, r, other.URL, 307)
	}))
	defer s.Close()
	if err := post(context.Background(), s.Client(), s.URL, "redirect", map[string]string{}, nil); err == nil || received != 0 {
		t.Fatalf("redirect followed")
	}
	if err := post(context.Background(), s.Client(), s.URL, "denied", map[string]string{}, nil); !errors.Is(err, ErrDenied) {
		t.Fatalf("403 classification: %v", err)
	}
	if err := post(context.Background(), s.Client(), "http://localhost", "test", nil, nil); err == nil {
		t.Fatal("HTTP accepted")
	}
}

func TestRegistrationKeepsOnlySafeLocalIdentityErrors(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/box/relay/challenge" {
			t.Errorf("unexpected request after local signing failed: %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"ok":true,"data":{"challenge":%q}}`, strings.Repeat("a", 104))
	}))
	defer s.Close()
	for _, failure := range []struct{ source, want error }{
		{ErrIdentityDir, ErrIdentityDir}, {ErrIdentityFile, ErrIdentityFile},
		{ErrIdentityACL, ErrIdentityACL}, {ErrIdentityKey, ErrIdentityKey},
		{errors.New("private diagnostic details"), ErrLocalIdentity},
	} {
		_, err := register(context.Background(), testLocal, bytes.Repeat([]byte{3}, 32), s.Client(), s.URL,
			func(Local, []byte) (string, error) { return "", failure.source })
		if err != failure.want {
			t.Errorf("registration error = %v, want %v", err, failure.want)
		}
	}
}

func TestInstalledIdentityFormat(t *testing.T) {
	tool, err := exec.LookPath("zerotier-idtool")
	if err != nil {
		t.Skip("optional official verifier not installed")
	}
	dir := t.TempDir()
	secret := filepath.Join(dir, "temporary.identity")
	message := filepath.Join(dir, "message")
	if err = exec.Command(tool, "generate", secret).Run(); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(secret)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("temporary local interoperability check")
	if err = os.WriteFile(message, msg, 0600); err != nil {
		t.Fatal(err)
	}
	sig, err := signIdentity(contents, string(contents[:10]), msg)
	if err != nil {
		t.Fatal(err)
	}
	if err = exec.Command(tool, "verify", secret, message, sig).Run(); err != nil {
		t.Fatal("official verifier rejected proof")
	}
	if _, err = signIdentity(contents, "2222222222", msg); err == nil {
		t.Fatal("wrong local identity accepted")
	}
}

func TestDiscoveryRequiresPrivateUniqueAdapterAndIP(t *testing.T) {
	mac, _ := net.ParseMAC("02:00:00:00:00:01")
	info := []byte(`{"online":true,"address":"123456789a"}`)
	nets := []byte(`[{"id":"123456789a000001","status":"OK","type":"PRIVATE","mac":"02:00:00:00:00:01","assignedAddresses":["192.0.2.11/24"]}]`)
	a := adapter{3, mac, []netip.Addr{testLocal.IP}, true}
	got, err := parseLocal(info, nets, []adapter{a})
	if err != nil || got[testLocal.Network] != testLocal {
		t.Fatalf("valid adapter: %v", err)
	}
	rootOffline := []byte(`{"online":false,"address":"123456789a"}`)
	got, err = parseLocal(rootOffline, nets, []adapter{a})
	if err != nil || got[testLocal.Network] != testLocal {
		t.Fatal("healthy private network was disabled just because roots were offline")
	}
	got, err = parseLocal(rootOffline, bytes.Replace(nets, []byte(`"OK"`), []byte(`"ACCESS_DENIED"`), 1), []adapter{a})
	if err != nil || len(got) != 0 {
		t.Fatal("root loss enabled a denied network")
	}
	dup := a
	dup.index = 4
	dup.mac = []byte{2, 0, 0, 0, 0, 2}
	for _, set := range []struct {
		nets     []byte
		adapters []adapter
	}{
		{nets, []adapter{a, a}}, {nets, []adapter{a, dup}}, {bytes.Replace(nets, []byte("PRIVATE"), []byte("PUBLIC"), 1), []adapter{a}},
		{bytes.Replace(nets, []byte("OK"), []byte("ACCESS_DENIED"), 1), []adapter{a}},
	} {
		got, err = parseLocal(info, set.nets, set.adapters)
		if err != nil || len(got) != 0 {
			t.Fatal("ambiguous or unauthorized interface accepted")
		}
	}
}
