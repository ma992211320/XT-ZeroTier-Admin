package srv

import (
	"net/http"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func (s *Server) handleDeviceRemark(w http.ResponseWriter, r *http.Request, _ *store.Device) {
	var req struct {
		ID     string              `json:"id"`
		Remark *proto.DeviceRemark `json:"remark"`
	}
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if req.ID == "" || req.Remark == nil {
		fail(w, http.StatusBadRequest, "设备备注信息不完整")
		return
	}
	if err := s.st.SetDeviceRemark(req.ID, store.DeviceRemark(*req.Remark)); err != nil {
		failErr(w, err)
		return
	}
	s.st.Audit(store.AuditEntry{Who: "管理员", IP: clientIP(r), Action: "device-remark", Target: req.ID})
	ok(w, nil)
}
