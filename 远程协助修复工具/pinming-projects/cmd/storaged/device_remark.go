package main

import "pinming-projects/internal/proto"

// SetDeviceRemark 保存储存端权限页上的客户端备注。
func (a *App) SetDeviceRemark(id string, remark proto.DeviceRemark) error {
	return a.cli.post("/api/admin/devices/remark", map[string]any{
		"id": id, "remark": remark,
	}, nil)
}
