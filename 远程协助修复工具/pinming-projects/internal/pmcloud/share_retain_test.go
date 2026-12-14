package pmcloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProjectShareRetentionWireCompatibility(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		if r.Method != http.MethodPost || r.URL.Path != "/api/desktop/software/pmcloud/retain" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("wrong request")
		}
		if body["install_id"] != "device" || body["refresh_token"] != "fixture" {
			t.Error("missing storage credential")
		}
		if calls == 0 {
			if _, exists := body["project_id"]; exists || body["share_id"] != "share" || body["on"] != true {
				t.Error("ambiguous share mutation")
			}
			_, _ = w.Write([]byte(`{"ok":true,"data":{"enabled":true,"retain_projects":["p"],"individual_projects":[],"retain_shares":["share"]}}`))
		} else {
			if _, exists := body["on"]; exists || body["project_id"] != "" {
				t.Error("state read must not modify anything")
			}
			_, _ = w.Write([]byte(`{"ok":true,"data":{"enabled":true,"retain_projects":["existing"]}}`))
		}
		calls++
	}))
	defer server.Close()
	device := Storage{API: API{Base: server.URL, HTTP: server.Client()}, InstallID: "device", Refresh: "fixture"}
	got, err := device.ShareRetain(context.Background(), "share", true)
	if err != nil || len(got.Shares) != 1 || len(got.Projects) != 1 || got.Individual == nil {
		t.Fatalf("new response %+v, %v", got, err)
	}
	got, err = device.Retain(context.Background(), "", nil)
	if err != nil || got.Shares != nil || len(got.Projects) != 1 || got.Projects[0] != "existing" {
		t.Fatalf("legacy response %+v, %v", got, err)
	}
}
