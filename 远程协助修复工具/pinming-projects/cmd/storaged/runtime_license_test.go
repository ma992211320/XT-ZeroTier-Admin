package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
)

func TestRuntimeRestoresListenerAfterLicenseRenewal(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	installID, err := license.EnsureInstallID(st.Root())
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}))
	signTicket := func(exp time.Time) license.Ticket {
		ticket := license.Ticket{InstallID: installID, UserID: 1, Exp: exp.Unix(),
			ServerTime: time.Now().Unix(), DailyCode: "TEST-1234", PublicKey: publicKey}
		digest := sha256.Sum256([]byte(ticket.SignPayload()))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		ticket.Signature = base64.StdEncoding.EncodeToString(signature)
		return ticket
	}
	fresh := signTicket(time.Now().Add(24 * time.Hour))
	var online atomic.Bool
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !online.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"ok":false,"message":"offline"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"ticket": fresh}})
	}))
	defer panel.Close()
	if err := st.UpdateSettings(func(settings *store.Settings) {
		settings.PanelBase = panel.URL
		settings.LANDirectOff = true
	}); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	rt := &Runtime{st: st, bs: &Bootstrap{Root: st.Root(), APIPort: port},
		srv: srv.New(srv.Config{Store: st, AdminToken: "test-admin"}), stop: make(chan struct{})}
	defer rt.srv.Stop()
	if err := rt.srv.Start([]string{"127.0.0.1"}, port, 0); err != nil {
		t.Fatal(err)
	}
	client := newAdminClient(&Bootstrap{APIPort: port, AdminToken: "test-admin"})
	if err := license.Save(st.Root(), &license.File{InstallID: installID, RefreshToken: "test-refresh", Ticket: fresh}); err != nil {
		t.Fatal(err)
	}
	rt.refreshLicense()
	if rt.licensePaused.Load() || !client.alive() {
		t.Fatal("网站暂不可用时，有效的本机许可应继续提供服务")
	}
	expired := signTicket(time.Now().Add(-3 * time.Hour))
	if err := license.Save(st.Root(), &license.File{InstallID: installID, RefreshToken: "test-refresh", Ticket: expired}); err != nil {
		t.Fatal(err)
	}
	rt.refreshLicense()
	if !rt.licensePaused.Load() || client.alive() {
		t.Fatal("许可过期且续票失败后应暂停监听")
	}
	rt.syncNetwork()
	if client.alive() {
		t.Fatal("调整网络地址不能绕过许可暂停")
	}
	online.Store(true)
	rt.refreshLicense()
	if rt.licensePaused.Load() || !client.alive() {
		t.Fatal("网站恢复且续票成功后，应自动重新监听")
	}
	if _, err := license.Check(st.Root(), time.Now()); err != nil {
		t.Fatalf("恢复监听必须有有效许可: %v", err)
	}
	close(rt.stop)
	rt.srv.Stop()
	rt.licensePaused.Store(true)
	rt.refreshLicense()
	if client.alive() {
		t.Fatal("主动停止后不能因续票自动重开监听")
	}
}
