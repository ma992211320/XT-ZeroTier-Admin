package srv

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func (h *harness) setProfile(tok, name string, accountID int) {
	h.t.Helper()
	h.login(tok, accountID, name)
}

func (h *harness) drivePut(tok, path, body string) {
	h.t.Helper()
	code, resp := h.do(http.MethodPost, "/api/drive/upload/init", tok, proto.DriveUploadInitReq{
		Path: path, Size: int64(len(body)),
	})
	if code != http.StatusOK {
		h.t.Fatalf("drive init %s: %d %s", path, code, resp.Message)
	}
	var init proto.UploadInitResp
	h.into(resp, &init)
	req, err := http.NewRequest(http.MethodPost,
		h.srv.URL+"/api/drive/upload/chunk?uploadId="+init.UploadID+"&index=0",
		bytes.NewReader([]byte(body)))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/octet-stream")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		h.t.Fatalf("drive chunk: %d", r.StatusCode)
	}
	code, resp = h.do(http.MethodPost, "/api/drive/upload/done", tok, map[string]string{"uploadId": init.UploadID})
	if code != http.StatusOK {
		h.t.Fatalf("drive done: %d %s", code, resp.Message)
	}
}

func TestDriveRejectsNoAccount(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	code, resp := h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusForbidden || !strings.Contains(resp.Message, "登录") {
		t.Fatalf("未登录应拒绝网盘: %d %q", code, resp.Message)
	}
}

func TestDriveOtherDeviceUploadLocked(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	a := h.approvedDevice("da", nil)
	b := h.approvedDevice("db", nil)
	h.setProfile(a, "张三", 11)
	h.setProfile(b, "李四", 11)
	h.drivePut(a, "表.xlsx", "v1")

	code, resp := h.do(http.MethodPost, "/api/drive/lock", a, proto.DrivePathReq{Path: "表.xlsx"})
	if code != http.StatusOK {
		t.Fatalf("A 加锁失败: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/drive/upload/init", b, proto.DriveUploadInitReq{
		Path: "表.xlsx", Size: 2,
	})
	if code != http.StatusForbidden {
		t.Fatalf("他设备上传应 403，得到 %d %s", code, resp.Message)
	}
	if !strings.Contains(resp.Message, "张三") {
		t.Fatalf("应提示谁在编辑: %s", resp.Message)
	}

	h.drivePut(a, "表.xlsx", "v2") // 同设备可覆盖

	code, resp = h.do(http.MethodGet, "/api/admin/drive", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("admin drive: %d %s", code, resp.Message)
	}
	var ov proto.DriveAdminOverview
	h.into(resp, &ov)
	if ov.Quota != store.DefaultDriveQuota || len(ov.Users) == 0 {
		t.Fatalf("管理页应对上占用: %+v", ov)
	}

	code, resp = h.do(http.MethodPost, "/api/admin/drive/unlock", h.admTok, proto.DriveAdminUnlockReq{
		AccountID: 11, Path: "表.xlsx",
	})
	if code != http.StatusOK {
		t.Fatalf("代解锁: %d %s", code, resp.Message)
	}
	h.drivePut(b, "表.xlsx", "v3")
}

func TestDriveProfileNameOnlyKeepsAccount(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	h.setProfile(tok, "赵六", 5)
	code, resp := h.do(http.MethodPost, "/api/profile", tok, map[string]string{"name": "赵六"})
	if code != http.StatusOK {
		t.Fatalf("只报姓名应兼容: %d %s", code, resp.Message)
	}
	d, err := h.st.DeviceByID("d1")
	if err != nil || d.VerifiedAccountID() != 5 {
		t.Fatalf("只报姓名不得清掉已验证账号: %+v %v", d, err)
	}
}

func TestDriveListAfterLogin(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	h.setProfile(tok, "用户", 1)
	code, resp := h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("已登录应能列网盘: %d %s", code, resp.Message)
	}
}

func TestDriveDownloadRejectsDir(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	h.setProfile(tok, "用户", 8)
	code, resp := h.do(http.MethodPost, "/api/drive/mkdir", tok, proto.DrivePathReq{Path: "合同/新"})
	if code != http.StatusOK {
		t.Fatalf("建夹: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/drive/download?path="+url.QueryEscape("合同/新"), tok, nil)
	if code != http.StatusBadRequest || !strings.Contains(resp.Message, "文件夹") {
		t.Fatalf("下载目录应拒绝: %d %q", code, resp.Message)
	}
}

func TestDriveMkdirAndListDir(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("d1", nil)
	h.setProfile(tok, "用户", 7)
	code, resp := h.do(http.MethodPost, "/api/drive/mkdir", tok, proto.DrivePathReq{Path: "合同/扫描"})
	if code != http.StatusOK {
		t.Fatalf("建夹: %d %s", code, resp.Message)
	}
	h.drivePut(tok, "合同/扫描/a.txt", "x")
	code, resp = h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, resp.Message)
	}
	var out proto.DriveListResp
	h.into(resp, &out)
	got := map[string]bool{}
	for _, f := range out.Files {
		got[f.Path] = f.IsDir
	}
	if !got["合同"] || !got["合同/扫描"] || got["合同/扫描/a.txt"] {
		t.Fatalf("清单应有夹和文件: %+v", out.Files)
	}
	code, resp = h.do(http.MethodPost, "/api/drive/delete", tok, proto.DrivePathReq{Path: "合同"})
	if code != http.StatusOK {
		t.Fatalf("删夹: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusOK {
		t.Fatal(resp.Message)
	}
	h.into(resp, &out)
	for _, f := range out.Files {
		if f.Path == "合同" || strings.HasPrefix(f.Path, "合同/") {
			t.Fatalf("删后残留 %s", f.Path)
		}
	}
	code, resp = h.do(http.MethodGet, "/api/admin/drive", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("admin drive: %d %s", code, resp.Message)
	}
	var ov proto.DriveAdminOverview
	h.into(resp, &ov)
	found := false
	for _, u := range ov.Users {
		if u.AccountID == 7 && u.RecycleBytes > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("删夹后管理页回收站应有占用: %+v", ov.Users)
	}
	code, resp = h.do(http.MethodPost, "/api/admin/drive/purge-recycle", h.admTok, proto.DriveAdminPurgeRecycleReq{AccountID: 7})
	if code != http.StatusOK {
		t.Fatalf("清空网盘回收站: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/admin/drive", h.admTok, nil)
	h.into(resp, &ov)
	for _, u := range ov.Users {
		if u.AccountID == 7 && u.RecycleBytes != 0 {
			t.Fatalf("清空后回收站应为 0: %+v", u)
		}
	}
}

func TestDriveDisabledBlocksUserKeepsAdmin(t *testing.T) {
	h := newHarness(t)
	defer h.close()

	code, resp := h.do(http.MethodGet, "/api/hello", "", nil)
	if code != http.StatusOK {
		t.Fatal(resp.Message)
	}
	var rep proto.DiscoverReply
	h.into(resp, &rep)
	if rep.DriveEnabled == nil || !*rep.DriveEnabled {
		t.Fatalf("缺省 hello 应开启: %+v", rep.DriveEnabled)
	}

	gb := 3.0
	code, resp = h.do(http.MethodPost, "/api/admin/drive/quota", h.admTok, proto.DriveAdminQuotaReq{QuotaGB: &gb})
	if code != http.StatusOK {
		t.Fatalf("改配额: %d %s", code, resp.Message)
	}
	want, _ := store.DriveQuotaBytesFromGB(3)

	tok := h.approvedDevice("d-off", nil)
	h.setProfile(tok, "张三", 21)
	h.drivePut(tok, "a.txt", "hello")

	code, resp = h.do(http.MethodPost, "/api/drive/upload/init", tok, proto.DriveUploadInitReq{Path: "b.txt", Size: 4})
	if code != http.StatusOK {
		t.Fatalf("init: %d %s", code, resp.Message)
	}
	var init proto.UploadInitResp
	h.into(resp, &init)

	code, resp = h.do(http.MethodPost, "/api/admin/settings", h.admTok, map[string]any{"driveDisabled": true})
	if code != http.StatusOK {
		t.Fatalf("关闭: %d %s", code, resp.Message)
	}
	var st store.Settings
	h.into(resp, &st)
	if st.DriveOn() || st.DriveQuota != want {
		t.Fatalf("关闭后开关或配额不对: on=%v quota=%d", st.DriveOn(), st.DriveQuota)
	}

	code, resp = h.do(http.MethodGet, "/api/hello", "", nil)
	h.into(resp, &rep)
	if rep.DriveEnabled == nil || *rep.DriveEnabled {
		t.Fatal("hello 应报关闭")
	}
	code, resp = h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusForbidden || !strings.Contains(resp.Message, "关闭") {
		t.Fatalf("list: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/drive/upload/init", tok, proto.DriveUploadInitReq{Path: "c.txt", Size: 1})
	if code != http.StatusForbidden {
		t.Fatalf("init 应拒绝: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/drive/download?path="+url.QueryEscape("a.txt"), tok, nil)
	if code != http.StatusForbidden {
		t.Fatalf("download: %d %s", code, resp.Message)
	}

	req, err := http.NewRequest(http.MethodPost,
		h.srv.URL+"/api/drive/upload/chunk?uploadId="+init.UploadID+"&index=0",
		bytes.NewReader([]byte("abcd")))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("网盘续传应拒绝: %d", r.StatusCode)
	}

	code, resp = h.do(http.MethodGet, "/api/admin/drive", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("admin: %d %s", code, resp.Message)
	}
	var ov proto.DriveAdminOverview
	h.into(resp, &ov)
	if ov.Enabled || ov.Quota != want {
		t.Fatalf("管理页应仍可见且为关闭: %+v", ov)
	}
	kept := false
	for _, u := range ov.Users {
		if u.AccountID == 21 && u.CurrentBytes > 0 {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("关闭后已有文件占用应还在: %+v", ov.Users)
	}

	sh := h.makeShare("公司")
	proj, err := h.st.CreateProject(sh.ID, "项目", []string{"初审"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.SetPerms("d-off", map[string]store.Perm{sh.ID: {Download: true, Upload: true}}); err != nil {
		t.Fatal(err)
	}
	done := h.uploadViaHTTP(tok, sh, proj, "初审", "x.txt", []byte("ok"), true)
	if !done.OK {
		t.Fatalf("项目上传不应受网盘开关影响: %+v", done)
	}

	code, resp = h.do(http.MethodPost, "/api/admin/settings", h.admTok, map[string]any{"driveDisabled": false})
	if code != http.StatusOK {
		t.Fatalf("再打开: %d %s", code, resp.Message)
	}
	var reopened store.Settings
	h.into(resp, &reopened)
	if !reopened.DriveOn() || reopened.DriveQuota != want {
		t.Fatalf("再打开后配额应仍在: on=%v quota=%d", reopened.DriveOn(), reopened.DriveQuota)
	}
	code, resp = h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("再打开后应可列清单: %d %s", code, resp.Message)
	}
}

func TestDriveAdminQuota(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	gb := 2.0
	code, resp := h.do(http.MethodPost, "/api/admin/drive/quota", h.admTok, proto.DriveAdminQuotaReq{QuotaGB: &gb})
	if code != http.StatusOK {
		t.Fatalf("改默认配额: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/admin/drive", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatal(resp.Message)
	}
	var ov proto.DriveAdminOverview
	h.into(resp, &ov)
	want, _ := store.DriveQuotaBytesFromGB(2)
	if ov.Quota != want {
		t.Fatalf("默认配额应为 2 GB，得到 %d", ov.Quota)
	}
	acc := 8.0
	code, resp = h.do(http.MethodPost, "/api/admin/drive/quota", h.admTok, proto.DriveAdminQuotaReq{AccountID: 9, QuotaGB: &acc})
	if code != http.StatusOK {
		t.Fatalf("改账号配额: %d %s", code, resp.Message)
	}
	tok := h.approvedDevice("d-q", nil)
	h.setProfile(tok, "配额", 9)
	code, resp = h.do(http.MethodGet, "/api/drive/list", tok, nil)
	if code != http.StatusOK {
		t.Fatal(resp.Message)
	}
	var list proto.DriveListResp
	h.into(resp, &list)
	got, _ := store.DriveQuotaBytesFromGB(8)
	if list.Quota != got {
		t.Fatalf("清单应返回账号配额: %d", list.Quota)
	}
	code, resp = h.do(http.MethodPost, "/api/admin/drive/quota", h.admTok, proto.DriveAdminQuotaReq{AccountID: 9})
	if code != http.StatusOK {
		t.Fatalf("取消覆盖: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/drive/list", tok, nil)
	h.into(resp, &list)
	if list.Quota != want {
		t.Fatalf("取消后应回默认 2 GB: %d", list.Quota)
	}
}
