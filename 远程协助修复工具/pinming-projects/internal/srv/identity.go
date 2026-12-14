package srv

import (
	"net/http"
	"strconv"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// installID 本机安装 ID，未激活时为空。
func (s *Server) installID() string {
	id, _, err := s.identityKey()
	if err != nil {
		return ""
	}
	return id
}

// verifyIdentity 用许可票里的网站公钥核对身份票，返回失效时间（含宽限）。
func (s *Server) verifyIdentity(t proto.IdentityTicket) (int64, error) {
	installID, pub, err := s.identityKey()
	if err != nil {
		return 0, err
	}
	id := license.Identity{
		InstallID: t.InstallID, AccountID: t.AccountID, Name: t.Name,
		Exp: t.Exp, ServerTime: t.ServerTime, Signature: t.Signature,
	}
	if err := id.Verify(installID, pub, time.Now()); err != nil {
		return 0, err
	}
	return t.Exp + int64(license.IdentityGrace/time.Second), nil
}

// applyIdentity 验票并写入设备。
func (s *Server) applyIdentity(d *store.Device, t proto.IdentityTicket, ip string) error {
	until, err := s.verifyIdentity(t)
	if err != nil {
		return err
	}
	if err := s.st.SetDeviceIdentity(d.ID, t.AccountID, t.Name, until); err != nil {
		return err
	}
	if d.VerifiedAccountID() != t.AccountID {
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: t.Name, IP: ip,
			Action: "identity-verified", Target: strconv.Itoa(t.AccountID)})
	}
	return nil
}

// handleIdentity 用户端提交网站身份票，验过后这台设备才算登录了该账号。
func (s *Server) handleIdentity(w http.ResponseWriter, r *http.Request, d *store.Device) {
	if d == adminDevice {
		fail(w, http.StatusBadRequest, "储存端本机不需要身份票")
		return
	}
	var req proto.IdentityReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if err := s.applyIdentity(d, req.Ticket, clientIP(r)); err != nil {
		fail(w, http.StatusForbidden, err.Error())
		return
	}
	s.notifyAclChanged()
	fresh, err := s.st.DeviceByID(d.ID)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, s.meOf(fresh))
}

// handleClearIdentity 用户端退出本站登录。
func (s *Server) handleClearIdentity(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	if d == adminDevice {
		ok(w, nil)
		return
	}
	if err := s.st.ClearDeviceIdentity(d.ID); err != nil {
		failErr(w, err)
		return
	}
	s.notifyAclChanged()
	ok(w, nil)
}

// handleMe 当前设备的身份。
func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	ok(w, s.meOf(d))
}

func (s *Server) meOf(d *store.Device) proto.Me {
	me := proto.Me{DeviceID: d.ID, Role: s.roleOf(d)}
	if d == adminDevice {
		me.Name = "储存端本机"
		me.AccountID = s.st.Settings().OwnerAccountID
		return me
	}
	if id := d.VerifiedAccountID(); id > 0 {
		me.AccountID = id
		me.Name = d.AccountName
		me.VerifiedUntil = d.AccountVerifiedUntil
	}
	return me
}
