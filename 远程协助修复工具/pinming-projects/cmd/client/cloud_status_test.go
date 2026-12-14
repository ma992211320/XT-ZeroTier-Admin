package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pinming-projects/internal/account"
	"pinming-projects/internal/panel"
	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/pmcloud"
)

func TestCloudStatusDistinguishesUnverifiedPermission(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  *pmcloud.Status
		err     error
		unknown bool
		open    bool
	}{
		{name: "available", status: &pmcloud.Status{Enabled: true}, open: true},
		{name: "disabled", status: &pmcloud.Status{Enabled: false}},
		{name: "no local identity", err: errCloudIdentityMissing},
		{name: "cloud off", err: &pmcloud.Error{Code: "CLOUD_OFF", HTTP: 503}},
		{name: "denied", err: &pmcloud.Error{Code: "FORBIDDEN", HTTP: 403}},
		{name: "invalid token", err: &pmcloud.Error{Code: "TOKEN_INVALID", HTTP: 401}},
		{name: "transport", err: errors.New("test diagnostic secret"), unknown: true},
		{name: "website", err: &pmcloud.Error{Code: "SERVICE_UNAVAILABLE", HTTP: 503}, unknown: true},
		{name: "still checking", unknown: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			view := cloudStatusView(test.status, test.err)
			if view.PermissionUnknown != test.unknown || view.Available != test.open {
				t.Fatalf("unexpected cloud status: %+v", view)
			}
			if !test.open && (view.CanUpload || view.CanDownload || len(view.Shares) != 0 || view.Message == "") {
				t.Fatalf("unavailable state grants access or lacks a message: %+v", view)
			}
			if strings.Contains(view.Message, "test diagnostic secret") {
				t.Fatal("untrusted diagnostic was exposed")
			}
		})
	}
}

func TestCloudStatusKeepsTypedCachedFailure(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	if err := account.Save(&account.File{Token: "test-token", User: panel.User{ID: 17}}); err != nil {
		t.Fatal(err)
	}
	app := &App{cli: pmclient.New(&pmclient.Config{InstallID: "storage", DeviceID: "device"})}
	client := app.cloudClient()
	if client == nil {
		t.Fatal("test account unavailable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"ok":false,"code":"CLOUD_OFF","message":"test diagnostic secret"}`)
	}))
	defer server.Close()
	client.Base = server.URL
	_, err := app.fetchCloudStatus(t.Context(), client)
	if !pmcloud.IsCode(err, "CLOUD_OFF") {
		t.Fatalf("wrong remote error: %v", err)
	}
	view := app.CloudStatus(false)
	if view.Available || view.PermissionUnknown || view.Message != "这台储存端还没开通云端" {
		t.Fatalf("cached denial lost its classification: %+v", view)
	}
	if err := account.Clear(); err != nil {
		t.Fatal(err)
	}
	view = app.CloudStatus(false)
	if view.Available || view.PermissionUnknown || view.Message != errCloudIdentityMissing.Error() {
		t.Fatalf("a cached remote denial overrode local sign-out: %+v", view)
	}
}
