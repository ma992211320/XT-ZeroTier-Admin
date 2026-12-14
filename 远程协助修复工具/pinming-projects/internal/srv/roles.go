package srv

import (
	"pinming-projects/internal/license"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// roleOf 设备当前账号的身份。只认网站身份票验过的账号。
func (s *Server) roleOf(d *store.Device) string {
	if d == adminDevice {
		return proto.RoleOwner
	}
	id := d.VerifiedAccountID()
	if id <= 0 {
		return proto.RoleUnverified
	}
	st := s.st.Settings()
	switch {
	case st.OwnerAccountID > 0 && id == st.OwnerAccountID:
		return proto.RoleOwner
	case st.IsDeputy(id):
		return proto.RoleDeputy
	default:
		return proto.RoleMember
	}
}

// isManager 管理员或副管理员：可以派工、改成员权限。
func (s *Server) isManager(d *store.Device) bool {
	r := s.roleOf(d)
	return r == proto.RoleOwner || r == proto.RoleDeputy
}

// effectiveDevice 管理员、副管理员在所有共享上全放行。返回副本，不改库里的设备。
func (s *Server) effectiveDevice(d *store.Device) *store.Device {
	if d == nil || d.Admin || !s.isManager(d) {
		return d
	}
	c := *d
	c.Admin = true
	return &c
}

// SyncOwner 从许可票刷新管理员账号。服务启动和每小时续票后调用。
func (s *Server) SyncOwner() {
	_ = s.st.SetOwnerAccount(license.OwnerAccount(s.st.Root()))
}
