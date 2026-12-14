package pmclient

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"pinming-projects/internal/proto"
)

func sessionServer(t *testing.T, handler http.HandlerFunc) KnownServer {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return KnownServer{Host: host, Port: port, InstallID: "selected"}
}

func writeSessionHello(w http.ResponseWriter, installID string) {
	_ = json.NewEncoder(w).Encode(proto.Resp{Success: true, Data: proto.DiscoverReply{
		Magic: proto.DiscoverMagic, APIVersion: proto.APIVersion, InstallID: installID,
	}})
}

func TestSessionChecksStorageBeforeSendingCredentials(t *testing.T) {
	var actual atomic.Value
	actual.Store("other")
	var registered atomic.Int32
	storage := sessionServer(t, func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/hello":
			if req.Header.Get("Authorization") != "" {
				t.Error("public Hello carried authorization")
			}
			writeSessionHello(w, actual.Load().(string))
		case "/api/register":
			registered.Add(1)
			if req.Header.Get("Authorization") != "Bearer secret" {
				t.Error("verified storage did not get credentials")
			}
			_ = json.NewEncoder(w).Encode(proto.Resp{Success: true, Data: proto.RegisterResp{Status: "approved"}})
		default:
			t.Errorf("unexpected path: %s", req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	client := NewSession(&Config{DeviceID: "device", Secret: "secret"}, storage, nil)
	t.Cleanup(client.Close)
	for _, identifier := range []string{"other", ""} {
		actual.Store(identifier)
		if _, err := client.Register(); !errors.Is(err, ErrStorageIdentityChanged) {
			t.Fatalf("registered against %q or gave the wrong error: %v", identifier, err)
		}
	}
	if got := registered.Load(); got != 0 {
		t.Fatalf("sent credentials before verifying identity: %d registrations", got)
	}
	actual.Store("selected")
	if _, err := client.Register(); err != nil {
		t.Fatal(err)
	}
	actual.Store("replacement")
	client.CloseIdleConnections()
	if _, err := client.Register(); !errors.Is(err, ErrStorageIdentityChanged) {
		t.Fatalf("replacement accepted credentials on a fresh connection: %v", err)
	}
	if _, err := client.Hello(); !errors.Is(err, ErrStorageIdentityChanged) {
		t.Fatalf("replacement not detected: %v", err)
	}
	if _, err := client.Register(); !errors.Is(err, ErrStorageIdentityChanged) {
		t.Fatalf("replacement accepted credentials: %v", err)
	}
	if got := registered.Load(); got != 1 {
		t.Fatalf("wrong number of registrations: %d", got)
	}
}

func TestSessionPreferencesUseIndependentSnapshots(t *testing.T) {
	global := &Config{Host: "default", DeviceID: "device", Secret: "secret",
		NetworkPlaces: map[string]bool{"shared-default": true}, PlacesMigrated: true}
	var saved Config
	first := NewSession(global, KnownServer{Host: "first", InstallID: "a"}, func(cfg Config) error {
		saved = cfg
		return nil
	})
	second := NewSession(global, KnownServer{Host: "second", InstallID: "b"}, nil)
	t.Cleanup(first.Close)
	t.Cleanup(second.Close)
	if err := first.UpdateConfig(func(cfg *Config) {
		cfg.SetPlaceOn("first-share", true)
		cfg.Host, cfg.InstallID, cfg.Secret = "other", "wrong", "wrong"
	}); err != nil {
		t.Fatal(err)
	}
	if saved.Host != "first" || saved.InstallID != "a" || saved.DeviceID != "device" ||
		saved.Secret != "secret" || !saved.PlaceOn("first-share") {
		t.Fatalf("wrong stored preferences or endpoint: %+v", saved)
	}
	saved.NetworkPlaces["first-share"] = false
	first.Config().NetworkPlaces["first-share"] = false
	if !first.Config().PlaceOn("first-share") || second.Config().PlaceOn("first-share") ||
		global.PlaceOn("first-share") || second.ServerKey() != "b" {
		t.Fatal("configuration leaked between snapshots or sessions")
	}
}

func TestClosingSessionCancelsRunningRequest(t *testing.T) {
	started := make(chan struct{})
	storage := sessionServer(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/hello" {
			writeSessionHello(w, "selected")
			return
		}
		close(started)
		<-req.Context().Done()
	})
	client := NewSession(nil, storage, nil)
	t.Cleanup(client.Close)
	done := make(chan error, 1)
	go func() {
		_, err := client.Me()
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	client.Close()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("request did not return cancellation: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("closed session left the request running")
	}
}

func TestStorageBackupUsesSamePendingRegistration(t *testing.T) {
	var registrations atomic.Int32
	var unavailable atomic.Bool
	var approved atomic.Bool
	var wrongBackup atomic.Bool
	handler := func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/hello":
			writeSessionHello(w, "selected")
		case "/api/register":
			if req.Header.Get("Authorization") != "Bearer secret" {
				t.Error("registration lost device credentials")
			}
			var body proto.RegisterReq
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.DeviceID != "device" {
				t.Errorf("registration changed device identity: %q, %v", body.DeviceID, err)
			}
			registrations.Add(1)
			status := "pending"
			if approved.Load() {
				status = "approved"
			}
			_ = json.NewEncoder(w).Encode(proto.Resp{Success: true, Data: proto.RegisterResp{Status: status}})
		default:
			t.Errorf("unexpected path: %s", req.URL.Path)
		}
	}
	primary := sessionServer(t, func(w http.ResponseWriter, req *http.Request) {
		if unavailable.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler(w, req)
	})
	backup, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.2", strconv.Itoa(primary.Port)))
	if err != nil {
		t.Fatal(err)
	}
	backupServer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if wrongBackup.Load() && req.URL.Path == "/api/hello" {
			writeSessionHello(w, "different-storage")
			return
		}
		handler(w, req)
	})}
	t.Cleanup(func() { _ = backupServer.Close() })
	go func() { _ = backupServer.Serve(backup) }()
	primary.BackupHosts = []string{"127.0.0.2"}
	defaults := &Config{DeviceID: "device", Secret: "secret"}
	client := NewSession(defaults, primary, nil)
	t.Cleanup(client.Close)

	first, err := client.Register()
	if err != nil || first.Status != "pending" {
		t.Fatalf("initial registration: %+v, %v", first, err)
	}

	unavailable.Store(true)
	client.CloseIdleConnections()
	pending, err := client.Register()
	if err != nil || pending.Status != "pending" {
		t.Fatalf("pending registration over backup: %+v, %v", pending, err)
	}
	approved.Store(true)
	result, err := client.Register()
	if err != nil || result.Status != "approved" || client.ServerKey() != "selected" {
		t.Fatalf("approval over backup: %+v, %v", result, err)
	}

	unavailable.Store(false)
	client.hotRoutes().check(context.Background())
	if _, err := client.Hello(); err != nil {
		t.Fatal(err)
	}
	if _, host := client.Route(); host != "127.0.0.2" {
		t.Fatalf("a recovered primary should not displace the working backup: %q", host)
	}
	unavailable.Store(true)

	// A new device can complete hello and submit even when the primary is
	// already unavailable at the time it first opens the storage.
	newClient := NewSession(defaults, primary, nil)
	t.Cleanup(newClient.Close)
	approved.Store(false)
	result, err = newClient.Register()
	if err != nil || result.Status != "pending" || registrations.Load() != 4 {
		t.Fatalf("first connection over backup: %+v, registrations %d, %v", result, registrations.Load(), err)
	}

	wrongBackup.Store(true)
	client.CloseIdleConnections()
	if _, err := client.Register(); err == nil || registrations.Load() != 4 {
		t.Fatalf("replacement backup received a registration: registrations %d, %v", registrations.Load(), err)
	}
}

func TestStorageStandbyKeepsAReadyHTTPConnection(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeSessionHello(w, "selected")
	}))
	t.Cleanup(primary.Close)
	host, portText, err := net.SplitHostPort(primary.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.2", portText))
	if err != nil {
		t.Fatal(err)
	}
	var warmedPeer atomic.Pointer[string]
	backupServer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/hello" {
			warmedPeer.CompareAndSwap(nil, &req.RemoteAddr)
			writeSessionHello(w, "selected")
			return
		}
		if peer := warmedPeer.Load(); peer == nil || *peer != req.RemoteAddr {
			t.Errorf("failover opened a new connection: warm = %v, used = %s", peer, req.RemoteAddr)
		}
		_ = json.NewEncoder(w).Encode(proto.Resp{Success: true, Data: proto.RegisterResp{Status: "pending"}})
	})}
	t.Cleanup(func() { _ = backupServer.Close() })
	go func() { _ = backupServer.Serve(backup) }()
	client := NewSession(&Config{DeviceID: "device", Secret: "secret"},
		KnownServer{Host: host, Port: port, InstallID: "selected", BackupHosts: []string{"127.0.0.2"}}, nil)
	t.Cleanup(client.Close)
	if _, err := client.Hello(); err != nil || warmedPeer.Load() == nil {
		t.Fatalf("startup did not open both paths: %v", err)
	}
	primary.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result, err := client.RegisterCtx(ctx)
	if err != nil || result.Status != "pending" {
		t.Fatalf("registration did not move to standby: %+v, %v", result, err)
	}
}
