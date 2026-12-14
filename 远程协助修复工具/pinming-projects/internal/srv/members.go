package srv

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

var (
	errNotManager = errors.New("只有管理员和副管理员可以管理成员")
	errNotOwner   = errors.New("只有管理员可以设置副管理员")
	errOverRank   = errors.New("副管理员不能修改管理员和其他副管理员")
)

// actorName 审计和「修改人」里显示的操作人。
func actorName(d *store.Device) string {
	if d == adminDevice {
		return "管理员（储存端本机）"
	}
	return d.Label()
}

func permsToProto(in map[string]store.Perm) map[string]proto.Perm {
	out := make(map[string]proto.Perm, len(in))
	for k, v := range in {
		out[k] = proto.Perm{Download: v.Download, Upload: v.Upload, Delete: v.Delete, Move: v.Move, Cloud: v.Cloud}
	}
	return out
}

func permsFromProto(in map[string]proto.Perm) map[string]store.Perm {
	out := make(map[string]store.Perm, len(in))
	for k, v := range in {
		out[k] = store.Perm{Download: v.Download, Upload: v.Upload, Delete: v.Delete, Move: v.Move, Cloud: v.Cloud}
	}
	return out
}

func samePerms(a, b map[string]store.Perm) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// buildMembers 把设备按已验证账号汇总。
func (s *Server) buildMembers(me *store.Device) proto.MembersPage {
	st := s.st.Settings()
	page := proto.MembersPage{
		MyRole:       s.roleOf(me),
		OwnerID:      st.OwnerAccountID,
		OwnerName:    st.OwnerAccountName,
		DeputyIDs:    append([]int{}, st.DeputyAccountIDs...),
		Members:      []proto.Member{},
		Pending:      []proto.MemberDevice{},
		Unverified:   []proto.MemberDevice{},
		Shares:       []proto.MemberShare{},
		LegacyAdmins: s.st.LegacyAdminCount(),
	}
	for _, sh := range s.st.ListShares() {
		page.Shares = append(page.Shares, proto.MemberShare{ID: sh.ID, Name: sh.Name, Kind: sh.Kind})
	}

	type acc struct {
		m        proto.Member
		machines []string
		pick     *store.Device
		mixed    bool
	}
	byAcc := map[int]*acc{}
	for _, d := range s.st.ListDevices() {
		md := proto.MemberDevice{
			ID: d.ID, Machine: d.Machine, User: d.User, IP: d.IP, Name: d.ShownName(),
			Status: d.Status, AccountID: d.VerifiedAccountID(), Verified: d.VerifiedAccountID() > 0,
			LegacyAdmin: d.Admin, Perms: permsToProto(d.Perms),
			CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt,
		}
		if d.Status == proto.DevicePending {
			page.Pending = append(page.Pending, md)
			continue
		}
		if d.Status != proto.DeviceApproved {
			continue
		}
		id := d.VerifiedAccountID()
		if id <= 0 {
			page.Unverified = append(page.Unverified, md)
			continue
		}
		a := byAcc[id]
		if a == nil {
			a = &acc{m: proto.Member{AccountID: id, Name: d.AccountName, Role: s.roleOf(d)}}
			byAcc[id] = a
		}
		a.m.Devices++
		a.machines = append(a.machines, d.Machine)
		if d.LastSeenAt > a.m.LastSeenAt {
			a.m.LastSeenAt = d.LastSeenAt
		}
		if a.pick != nil && !samePerms(a.pick.Perms, d.Perms) {
			a.mixed = true
		}
		if a.pick == nil || d.PermsUpdatedAt > a.pick.PermsUpdatedAt {
			a.pick = d
		}
	}
	for _, a := range byAcc {
		sort.Strings(a.machines)
		a.m.Machines = strings.Join(a.machines, "、")
		a.m.Perms = permsToProto(a.pick.Perms)
		a.m.PermsMixed = a.mixed
		a.m.PermsUpdatedBy = a.pick.PermsUpdatedBy
		a.m.PermsUpdatedAt = a.pick.PermsUpdatedAt
		if a.m.Name == "" {
			a.m.Name = fmt.Sprintf("账号 %d", a.m.AccountID)
		}
		page.Members = append(page.Members, a.m)
	}
	rank := map[string]int{proto.RoleOwner: 0, proto.RoleDeputy: 1, proto.RoleMember: 2}
	sort.Slice(page.Members, func(i, j int) bool {
		a, b := page.Members[i], page.Members[j]
		if rank[a.Role] != rank[b.Role] {
			return rank[a.Role] < rank[b.Role]
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.AccountID < b.AccountID
	})
	return page
}

// knownAccounts 设备表里出现过、验过身份的账号。
func (s *Server) knownAccounts() map[int]bool {
	out := map[int]bool{}
	for _, d := range s.st.ListDevices() {
		if d.AccountID > 0 && d.AccountVerifiedUntil > 0 {
			out[d.AccountID] = true
		}
	}
	return out
}

func (s *Server) handleMembers(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, errNotManager.Error())
		return
	}
	ok(w, s.buildMembers(d))
}

func (s *Server) handleSetDeputies(w http.ResponseWriter, r *http.Request, d *store.Device) {
	if s.roleOf(d) != proto.RoleOwner {
		fail(w, http.StatusForbidden, errNotOwner.Error())
		return
	}
	var req proto.DeputiesReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	known := s.knownAccounts()
	old := map[int]bool{}
	for _, id := range s.st.Settings().DeputyAccountIDs {
		old[id] = true
	}
	for _, id := range req.AccountIDs {
		// 已是副管理员的可以留着（哪怕设备已删），新加的必须在本机出现过
		if !old[id] && !known[id] {
			fail(w, http.StatusBadRequest, fmt.Sprintf("账号 %d 没有在本储存端登录过", id))
			return
		}
	}
	if err := s.st.SetDeputies(req.AccountIDs); err != nil {
		failErr(w, err)
		return
	}
	ids := s.st.Settings().DeputyAccountIDs
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprint(id))
	}
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: actorName(d), IP: clientIP(r),
		Action: "set-deputies", Target: strings.Join(parts, ","), Result: "ok"})
	ok(w, s.buildMembers(d))
}

// canTouchAccount 副管理员只能改普通成员。
func (s *Server) canTouchAccount(actor *store.Device, accountID int) bool {
	if s.roleOf(actor) == proto.RoleOwner {
		return true
	}
	st := s.st.Settings()
	return accountID != st.OwnerAccountID && !st.IsDeputy(accountID)
}

func (s *Server) handleSetMemberPerms(w http.ResponseWriter, r *http.Request, d *store.Device) {
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, errNotManager.Error())
		return
	}
	var req proto.MemberPermsReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	if len(req.AccountIDs) == 0 && len(req.DeviceIDs) == 0 {
		fail(w, http.StatusBadRequest, "没有选中成员")
		return
	}
	for _, id := range req.AccountIDs {
		if !s.canTouchAccount(d, id) {
			fail(w, http.StatusForbidden, errOverRank.Error())
			return
		}
	}
	devs := make([]*store.Device, 0, len(req.DeviceIDs))
	for _, id := range req.DeviceIDs {
		dev, err := s.st.DeviceByID(id)
		if err != nil {
			fail(w, http.StatusBadRequest, "设备不存在，请刷新")
			return
		}
		if acc := dev.VerifiedAccountID(); acc > 0 && !s.canTouchAccount(d, acc) {
			fail(w, http.StatusForbidden, errOverRank.Error())
			return
		}
		devs = append(devs, dev)
	}
	perms := permsFromProto(req.Perms)
	by := actorName(d)
	n := 0
	if len(req.AccountIDs) > 0 {
		c, err := s.st.SetPermsByAccounts(req.AccountIDs, perms, by)
		if err != nil {
			failErr(w, err)
			return
		}
		n += c
	}
	for _, dev := range devs {
		if err := s.st.SetPermsBy(dev.ID, perms, by); err != nil {
			failErr(w, err)
			return
		}
		n++
	}
	target := make([]string, 0, len(req.AccountIDs)+len(req.DeviceIDs))
	for _, id := range req.AccountIDs {
		target = append(target, fmt.Sprintf("账号%d", id))
	}
	target = append(target, req.DeviceIDs...)
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: by, IP: clientIP(r),
		Action: "member-perms", Target: strings.Join(target, ","), Result: fmt.Sprintf("%d 台设备", n)})
	s.notifyAclChanged()
	ok(w, map[string]any{"devices": n})
}

func (s *Server) handleApproveMember(w http.ResponseWriter, r *http.Request, d *store.Device) {
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, errNotManager.Error())
		return
	}
	var req proto.MemberApproveReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	dev, err := s.st.DeviceByID(req.DeviceID)
	if err != nil {
		fail(w, http.StatusBadRequest, "设备不存在，请刷新")
		return
	}
	if dev.Status != proto.DevicePending {
		fail(w, http.StatusConflict, "这台设备已不在待批准状态，请刷新")
		return
	}
	acc := dev.VerifiedAccountID()
	if acc > 0 && !s.canTouchAccount(d, acc) {
		fail(w, http.StatusForbidden, errOverRank.Error())
		return
	}
	by := actorName(d)
	if req.Reject {
		if err := s.st.SetDeviceStatus(dev.ID, proto.DeviceRevoked, "已拒绝"); err != nil {
			failErr(w, err)
			return
		}
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: by, IP: clientIP(r),
			Action: "device-revoked", Target: dev.ID, Result: "拒绝"})
		s.notifyAclChanged()
		ok(w, nil)
		return
	}
	perms := permsFromProto(req.Perms)
	if req.Perms == nil {
		perms = s.st.AccountPerms(acc)
	}
	if err := s.st.SetPermsBy(dev.ID, perms, by); err != nil {
		failErr(w, err)
		return
	}
	if err := s.st.SetDeviceStatus(dev.ID, proto.DeviceApproved, ""); err != nil {
		failErr(w, err)
		return
	}
	s.brk.Reset(dev.ID)
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: by, IP: clientIP(r),
		Action: "device-approved", Target: dev.ID, Result: dev.Label()})
	s.notifyAclChanged()
	ok(w, s.trySyncDisplayNames())
}

// handleMemberPrefill 待批准设备按其账号现有权限预填。
func (s *Server) handleMemberPrefill(w http.ResponseWriter, r *http.Request, d *store.Device) {
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, errNotManager.Error())
		return
	}
	dev, err := s.st.DeviceByID(r.URL.Query().Get("deviceId"))
	if err != nil {
		fail(w, http.StatusBadRequest, "设备不存在，请刷新")
		return
	}
	ok(w, permsToProto(s.st.AccountPerms(dev.VerifiedAccountID())))
}
