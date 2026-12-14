package srv

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func TestAdminDeviceNamesUseConfiguredNetwork(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	const network, node = "1234567890abcdef", "abcdef0123"
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/networks/"+network+"/ip-names" || r.URL.Query().Get("device_names") != "1" || r.Header.Get("Authorization") != "Bearer test-panel-token" {
			t.Errorf("unexpected panel request %s", r.URL)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true, "network_id": network,
			"ip_names": map[string]string{"10.60.1.5": "面板账号", "10.60.1.6": "旧版账号"},
			"device_names": map[string]any{
				node:         map[string]any{"name": "公司工作站", "ips": []string{"10.60.1.5"}},
				"fedcba4321": map[string]any{"name": "档案电脑", "ips": []string{"10.60.1.6"}},
			},
		})
	}))
	defer panel.Close()
	if code, resp := h.do(http.MethodPost, "/api/register", "", map[string]string{
		"deviceId": "new-client", "machine": "WORK-PC", "secret": "test-secret", "zeroTierNodeId": " ABCDEF0123 ",
	}); code != http.StatusOK || !resp.Success {
		t.Fatalf("register: HTTP %d %+v", code, resp)
	}
	h.st.TouchDevice("new-client", "192.168.1.5")
	if err := h.st.SetDeviceAccountName("new-client", "登录账号"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.Register("old-client", "ARCHIVE-PC", "legacy", "10.60.1.6", "other-secret"); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]proto.Device {
		t.Helper()
		code, resp := h.do(http.MethodGet, "/api/admin/devices", h.admTok, nil)
		if code != http.StatusOK || !resp.Success {
			t.Fatalf("device list: HTTP %d %+v", code, resp)
		}
		var devices []proto.Device
		h.into(resp, &devices)
		res := make(map[string]proto.Device)
		for _, d := range devices {
			res[d.ID] = d
		}
		return res
	}
	if got := read()["new-client"]; got.ZeroTierName != "" {
		t.Fatalf("name with no configured panel: %+v", got)
	}
	if err := h.st.UpdateSettings(func(s *store.Settings) {
		s.PanelBase, s.PanelToken, s.NetworkID = panel.URL, "test-panel-token", network
	}); err != nil {
		t.Fatal(err)
	}
	if code, resp := h.do(http.MethodPost, "/api/admin/refresh-names", h.admTok, struct{}{}); code != http.StatusOK || !resp.Success {
		t.Fatalf("panel refresh: HTTP %d %+v", code, resp)
	}
	devices := read()
	if got := devices["new-client"]; got.ZeroTierName != "公司工作站" || got.DisplayName != "登录账号" || got.IP != "192.168.1.5" {
		t.Fatalf("LAN client should keep account name and receive node label: %+v", got)
	}
	if got := devices["old-client"]; got.ZeroTierName != "档案电脑" || got.DisplayName != "旧版账号" {
		t.Fatalf("older client should also have a label from its assigned IP: %+v", got)
	}
	if err := h.st.UpdateSettings(func(s *store.Settings) { s.NetworkID = "ea60801b1fd2e5cc" }); err != nil {
		t.Fatal(err)
	}
	devices = read()
	if devices["new-client"].ZeroTierName != "" || devices["old-client"].ZeroTierName != "" {
		t.Fatalf("cached names leaked across networks: %+v", devices)
	}
}
