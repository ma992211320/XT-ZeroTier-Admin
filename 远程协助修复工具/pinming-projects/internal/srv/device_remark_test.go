package srv

import (
	"net/http"
	"testing"

	"pinming-projects/internal/proto"
)

func TestAdminDeviceRemark(t *testing.T) {
	h := newHarness(t)
	t.Cleanup(h.close)
	userToken := h.approvedDevice("test-device", nil)
	path := "/api/admin/devices/remark"
	remark := proto.DeviceRemark{Name: "档案室", Company: "公司", Branch: "分公司", Phone: "0575-00000000", Other: "联系人"}
	request := map[string]any{"id": "test-device", "remark": remark}
	if code, _ := h.do(http.MethodPost, path, userToken, request); code != http.StatusForbidden {
		t.Fatalf("device token updated admin-only remarks: HTTP %d", code)
	}
	if code, _ := h.do(http.MethodGet, "/api/admin/devices", userToken, nil); code != http.StatusForbidden {
		t.Fatalf("device token accessed admin-only remarks: HTTP %d", code)
	}
	if code, resp := h.do(http.MethodPost, path, h.admTok, request); code != http.StatusOK || !resp.Success {
		t.Fatalf("setting remark: HTTP %d %+v", code, resp)
	}
	if code, resp := h.do(http.MethodPost, path, h.admTok, map[string]any{"id": "test-device"}); code != http.StatusBadRequest || resp.Success {
		t.Fatalf("missing remark not rejected: HTTP %d %+v", code, resp)
	}

	read := func() proto.Device {
		t.Helper()
		code, resp := h.do(http.MethodGet, "/api/admin/devices", h.admTok, nil)
		if code != http.StatusOK || !resp.Success {
			t.Fatalf("listing device: HTTP %d %+v", code, resp)
		}
		var devices []proto.Device
		h.into(resp, &devices)
		if len(devices) != 1 {
			t.Fatalf("listing returned %d devices", len(devices))
		}
		return devices[0]
	}
	if device := read(); device.Remark == nil || *device.Remark != remark || device.Status != "approved" {
		t.Fatalf("unexpected device: %+v", device)
	}
	request["remark"] = proto.DeviceRemark{}
	if code, resp := h.do(http.MethodPost, path, h.admTok, request); code != http.StatusOK || !resp.Success {
		t.Fatalf("clearing remark: HTTP %d %+v", code, resp)
	}
	if device := read(); device.Remark != nil {
		t.Fatalf("cleared remark remained: %+v", device.Remark)
	}
}
