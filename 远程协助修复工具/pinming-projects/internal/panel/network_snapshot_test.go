package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestAclSyncCarriesHostNetworkWithInstallationCredentials(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/software/acl-sync" {
			t.Errorf("unexpected network reporting endpoint: %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"commands": []any{}}})
	}))
	defer srv.Close()
	for _, ips := range [][]string{{"192.168.42.41"}, {}} {
		_, err := New(srv.URL).AclSyncWith("installation-a", "test-only-refresh", nil, nil, nil, nil,
			map[string]any{"host_network": map[string]any{"zerotier_ips": ips}})
		if err != nil {
			t.Fatal(err)
		}
		if got["install_id"] != "installation-a" || got["refresh_token"] != "test-only-refresh" {
			t.Fatal("network report lost installation authentication")
		}
		want := make([]any, len(ips))
		for i, ip := range ips {
			want[i] = ip
		}
		if !reflect.DeepEqual(got["host_network"], map[string]any{"zerotier_ips": want}) {
			t.Fatalf("network report changed in transit: %#v", got["host_network"])
		}
	}
}
