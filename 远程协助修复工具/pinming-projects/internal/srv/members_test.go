package srv

import (
	"net/http"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// memberSetup 管理员 1、副管理员 2、成员 3（两台电脑）、未验证一台。
func memberSetup(t *testing.T) (h *harness, owner, deputy, member string, sh *store.Share) {
	h = newHarness(t)
	sh = h.makeShare("图纸")
	if err := h.st.SetOwnerAccount(1); err != nil {
		t.Fatal(err)
	}
	owner = h.approvedDevice("o1", nil)
	h.login(owner, 1, "老板")
	deputy = h.approvedDevice("dp", nil)
	h.login(deputy, 2, "副手")
	if err := h.st.SetDeputies([]int{2}); err != nil {
		t.Fatal(err)
	}
	member = h.approvedDevice("m1", nil)
	h.login(member, 3, "张三")
	m2 := h.approvedDevice("m2", nil)
	h.login(m2, 3, "张三")
	h.approvedDevice("u1", nil)
	return
}

func (h *harness) members(tok string) proto.MembersPage {
	h.t.Helper()
	code, resp := h.do(http.MethodGet, "/api/members", tok, nil)
	if code != http.StatusOK {
		h.t.Fatalf("members: %d %s", code, resp.Message)
	}
	var p proto.MembersPage
	h.into(resp, &p)
	return p
}

func TestOwnerFromLicenseAndRoles(t *testing.T) {
	h, owner, deputy, member, sh := memberSetup(t)
	defer h.close()
	for tok, want := range map[string]string{owner: proto.RoleOwner, deputy: proto.RoleDeputy, member: proto.RoleMember} {
		_, resp := h.do(http.MethodGet, "/api/me", tok, nil)
		var me proto.Me
		h.into(resp, &me)
		if me.Role != want {
			t.Fatalf("身份应为 %s: %+v", want, me)
		}
	}
	// 管理员、副管理员即使没勾权限，也能看到全部共享
	_, resp := h.do(http.MethodGet, "/api/shares", deputy, nil)
	var shares []proto.Share
	h.into(resp, &shares)
	if len(shares) != 1 || shares[0].ID != sh.ID || !shares[0].CanDelete {
		t.Fatalf("副管理员应全放行: %+v", shares)
	}
	if code, _ := h.do(http.MethodGet, "/api/members", member, nil); code != http.StatusForbidden {
		t.Fatalf("普通成员不能看成员页: %d", code)
	}

	p := h.members(owner)
	if p.OwnerID != 1 || p.OwnerName != "老板" || len(p.Members) != 3 || len(p.Unverified) != 1 {
		t.Fatalf("成员页汇总不对: %+v", p)
	}
	if p.Members[0].Role != proto.RoleOwner || p.Members[1].Role != proto.RoleDeputy || p.Members[2].Devices != 2 {
		t.Fatalf("成员排序或设备数不对: %+v", p.Members)
	}
}

func TestBatchPermsAppliesToAllDevicesOfAccount(t *testing.T) {
	h, _, deputy, _, sh := memberSetup(t)
	defer h.close()
	code, resp := h.do(http.MethodPut, "/api/members/perms", deputy, proto.MemberPermsReq{
		AccountIDs: []int{3},
		Perms:      map[string]proto.Perm{sh.ID: {Download: true, Upload: true}},
	})
	if code != http.StatusOK {
		t.Fatalf("批量改权限: %d %s", code, resp.Message)
	}
	for _, id := range []string{"m1", "m2"} {
		d, _ := h.st.DeviceByID(id)
		if p := d.Perms[sh.ID]; !p.Download || !p.Upload || p.Delete {
			t.Fatalf("%s 权限没跟着改: %+v", id, d.Perms)
		}
		if d.PermsUpdatedBy == "" || d.PermsUpdatedAt == "" {
			t.Fatalf("应记修改人: %+v", d)
		}
	}
}

func TestDeputyCannotTouchOwnerOrDeputies(t *testing.T) {
	h, owner, deputy, _, sh := memberSetup(t)
	defer h.close()
	perms := map[string]proto.Perm{sh.ID: {Download: true}}
	for _, acc := range []int{1, 2} {
		code, _ := h.do(http.MethodPut, "/api/members/perms", deputy, proto.MemberPermsReq{AccountIDs: []int{acc}, Perms: perms})
		if code != http.StatusForbidden {
			t.Fatalf("副管理员改账号 %d 应拒绝: %d", acc, code)
		}
	}
	if code, _ := h.do(http.MethodPut, "/api/members/deputies", deputy, proto.DeputiesReq{AccountIDs: []int{3}}); code != http.StatusForbidden {
		t.Fatalf("副管理员不能设副管理员: %d", code)
	}
	code, resp := h.do(http.MethodPut, "/api/members/deputies", owner, proto.DeputiesReq{AccountIDs: []int{3}})
	if code != http.StatusOK {
		t.Fatalf("管理员设副管理员: %d %s", code, resp.Message)
	}
	if st := h.st.Settings(); !st.IsDeputy(3) || st.IsDeputy(2) {
		t.Fatalf("副管理员名单不对: %+v", st.DeputyAccountIDs)
	}
	if code, _ := h.do(http.MethodPut, "/api/members/deputies", owner, proto.DeputiesReq{AccountIDs: []int{99}}); code != http.StatusBadRequest {
		t.Fatalf("没登录过的账号不能设为副管理员: %d", code)
	}
}

func TestApprovePrefillsAccountPerms(t *testing.T) {
	h, owner, _, _, sh := memberSetup(t)
	defer h.close()
	if _, err := h.st.SetPermsByAccounts([]int{3}, map[string]store.Perm{sh.ID: {Download: true, Delete: true}}, "测试"); err != nil {
		t.Fatal(err)
	}
	secret := store.NewSecret()
	code, resp := h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": "m3", "machine": "PC-m3", "user": "u", "secret": secret,
		"identity": h.identity(3, "张三"),
	})
	if code != http.StatusOK {
		t.Fatalf("注册: %d %s", code, resp.Message)
	}
	p := h.members(owner)
	if len(p.Pending) != 1 || p.Pending[0].AccountID != 3 {
		t.Fatalf("待批准应带已验证账号: %+v", p.Pending)
	}
	code, resp = h.do(http.MethodPost, "/api/members/approve", owner, proto.MemberApproveReq{DeviceID: "m3"})
	if code != http.StatusOK {
		t.Fatalf("批准: %d %s", code, resp.Message)
	}
	d, _ := h.st.DeviceByID("m3")
	if d.Status != "approved" || !d.Perms[sh.ID].Delete {
		t.Fatalf("批准时应预填账号权限: %+v", d)
	}
}

func TestLegacyAdminMigratesToDeputy(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	_ = h.st.SetOwnerAccount(1)
	tok := h.approvedDevice("old", nil)
	if err := h.st.SetDeviceAdmin("old", true); err != nil {
		t.Fatal(err)
	}
	if h.st.LegacyAdminCount() != 1 {
		t.Fatal("未验证设备应保留旧勾选")
	}
	h.login(tok, 7, "老管理员")
	if h.st.LegacyAdminCount() != 0 || !h.st.Settings().IsDeputy(7) {
		t.Fatalf("验证后应转为副管理员: %+v", h.st.Settings())
	}
}
