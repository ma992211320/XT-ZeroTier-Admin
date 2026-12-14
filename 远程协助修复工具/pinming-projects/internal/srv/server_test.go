package srv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// 端到端跑真实的 HTTP 栈：鉴权、权限、分块上传、Range 下载、版本。
// 用 httptest 起服务，不碰真实端口和 Windows API。

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	s      *Server
	st     *store.Store
	admTok string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, pub := testIdentityKey(t)
	s := New(Config{Store: st, Version: "test", AdminToken: "ADMIN-TOKEN",
		IdentityKey: func() (string, string, error) { return testInstallID, pub, nil }})
	s.SetListenIP("127.0.0.1")
	return &harness{t: t, srv: httptest.NewServer(s.Routes()), s: s, st: st, admTok: "ADMIN-TOKEN"}
}

func (h *harness) srvObj() *Server { return h.s }

func (h *harness) close() { h.srv.Close() }

// do 发一个请求，返回状态码与解出的信封。
func (h *harness) do(method, path, token string, body any) (int, proto.Resp) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out proto.Resp
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// into 把信封里的 Data 重新解成目标结构。
func (h *harness) into(r proto.Resp, v any) {
	h.t.Helper()
	b, err := json.Marshal(r.Data)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		h.t.Fatalf("解析返回失败: %v (原始 %s)", err, b)
	}
}

// approvedDevice 注册并批准一台设备，返回它的令牌。
func (h *harness) approvedDevice(id string, perms map[string]store.Perm) string {
	h.t.Helper()
	secret := store.NewSecret()
	code, _ := h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": id, "machine": "PC-" + id, "user": "u", "secret": secret,
	})
	if code != http.StatusOK {
		h.t.Fatalf("注册失败: %d", code)
	}
	if err := h.st.SetDeviceStatus(id, "approved", ""); err != nil {
		h.t.Fatal(err)
	}
	if perms != nil {
		if err := h.st.SetPerms(id, perms); err != nil {
			h.t.Fatal(err)
		}
	}
	return secret
}

// asOwner 把已批准设备标成激活这台储存端的管理员。
func (h *harness) asOwner(deviceID string) {
	h.t.Helper()
	if err := h.st.SetOwnerAccount(7); err != nil {
		h.t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).Unix()
	if err := h.st.SetDeviceIdentity(deviceID, 7, "管理员", until); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) makeShare(name string) *store.Share {
	h.t.Helper()
	sh, err := h.st.CreateShare(name, []string{"初审", "终审"}, 3)
	if err != nil {
		h.t.Fatal(err)
	}
	return sh
}

// ---------------------------------------------------------------------------

func TestHelloIsPublic(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	code, resp := h.do(http.MethodGet, "/api/hello", "", nil)
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("hello 应当无需令牌就能访问: %d %+v", code, resp)
	}
	var rep proto.DiscoverReply
	h.into(resp, &rep)
	if rep.Magic != proto.DiscoverMagic || rep.APIVersion != proto.APIVersion {
		t.Errorf("hello 返回内容不对: %+v", rep)
	}
	if rep.CatalogRev < 1 {
		t.Errorf("hello 应带文件名目录版本，得到 %d", rep.CatalogRev)
	}
	if !rep.CatalogQuery {
		t.Error("hello 应声明支持关键词目录查询")
	}
}

func TestSearchCatalogFiltersByPerm(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	mine := h.makeShare("我的共享")
	other := h.makeShare("别人的共享")
	p, err := h.st.CreateProject(mine.ID, "示例工程", []string{"初审"}, "测")
	if err != nil {
		t.Fatal(err)
	}
	op, err := h.st.CreateProject(other.ID, "别的", []string{"初审"}, "测")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.MkdirCategory(p.ID, "初审", "", "自己的"); err != nil {
		t.Fatal(err)
	}
	if err := h.st.MkdirCategory(op.ID, "初审", "", "别人的"); err != nil {
		t.Fatal(err)
	}
	if err := h.st.MkdirDrive(7, "我的合同"); err != nil {
		t.Fatal(err)
	}
	if err := h.st.MkdirDrive(8, "别人的网盘"); err != nil {
		t.Fatal(err)
	}
	h.st.SyncCatalog()
	tok := h.approvedDevice("mem", map[string]store.Perm{
		mine.ID: {Download: true},
	})
	until := time.Now().Add(time.Hour).Unix()
	if err := h.st.SetDeviceIdentity("mem", 7, "甲", until); err != nil {
		t.Fatal(err)
	}
	code, resp := h.do(http.MethodGet, "/api/search/catalog", tok, nil)
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("catalog: %d %s", code, resp.Message)
	}
	var cat proto.CatalogResp
	h.into(resp, &cat)
	seen := map[string]bool{}
	var projectRoot proto.CatalogItem
	for _, it := range cat.Items {
		seen[it.Name] = true
		if it.ProjectRoot && it.ProjectID == p.ID {
			projectRoot = it
		}
	}
	if !seen["自己的"] || seen["别人的"] {
		t.Fatalf("共享过滤不对: %+v", cat.Items)
	}
	if projectRoot.Name != "示例工程" || !projectRoot.IsDir || projectRoot.FileID != "" || seen["别的"] {
		t.Fatalf("项目根目录标识或可见性不对: root=%+v, items=%+v", projectRoot, cat.Items)
	}
	if !seen["我的合同"] || seen["别人的网盘"] {
		t.Fatalf("网盘过滤不对: %+v", cat.Items)
	}
	for _, query := range []string{" 示例工程 ", "别的", ""} {
		code, resp := h.do(http.MethodGet, "/api/search/catalog?q="+url.QueryEscape(query), tok, nil)
		if code != http.StatusOK || !resp.Success {
			t.Fatalf("query %q: %d %s", query, code, resp.Message)
		}
		var matches proto.CatalogResp
		h.into(resp, &matches)
		if matches.Rev != cat.Rev || matches.Items == nil {
			t.Fatalf("query %q did not preserve the catalog response: %+v", query, matches)
		}
		if query == " 示例工程 " {
			if len(matches.Items) == 0 || matches.Items[0] != projectRoot {
				t.Fatalf("query %q did not rank the matching root first: %+v", query, matches.Items)
			}
			for _, item := range matches.Items {
				if item.ShareID != mine.ID {
					t.Fatalf("query %q returned a non-matching entry: %+v", query, item)
				}
			}
		} else if len(matches.Items) != 0 {
			t.Fatalf("query %q returned unexpected entries: %+v", query, matches.Items)
		}
	}
}

func TestSearchCatalogIncludesScan(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	ext := t.TempDir()
	if err := os.WriteFile(filepath.Join(ext, "图纸.pdf"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh, err := h.st.CreateScanShare("扫描文件夹", ext)
	if err != nil {
		t.Fatal(err)
	}
	h.st.SyncCatalog()
	tok := h.approvedDevice("sc", map[string]store.Perm{
		sh.ID: {Download: true},
	})
	code, resp := h.do(http.MethodGet, "/api/search/catalog", tok, nil)
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("catalog: %d %s", code, resp.Message)
	}
	var cat proto.CatalogResp
	h.into(resp, &cat)
	var hit proto.CatalogItem
	for _, it := range cat.Items {
		if it.Name == "图纸.pdf" {
			hit = it
		}
	}
	if hit.Kind != "scan" || hit.ShareID != sh.ID {
		t.Fatalf("应返回扫描文件: %+v", cat.Items)
	}
	other := h.approvedDevice("no", map[string]store.Perm{})
	code, resp = h.do(http.MethodGet, "/api/search/catalog", other, nil)
	if code != http.StatusOK {
		t.Fatalf("catalog: %d %s", code, resp.Message)
	}
	h.into(resp, &cat)
	for _, it := range cat.Items {
		if it.Name == "图纸.pdf" {
			t.Fatal("无权限不应看到扫描文件")
		}
	}
}

func TestSearchCatalogRefreshFindsExternalChanges(t *testing.T) {
	h := newHarness(t)
	defer h.st.Close()
	defer h.close()
	root := t.TempDir()
	share, err := h.st.CreateScanShare("扫描资料", root)
	if err != nil {
		t.Fatal(err)
	}
	h.st.SyncCatalog()
	token := h.approvedDevice("refresh", map[string]store.Perm{share.ID: {Download: true}})
	const keyword = "/api/search/catalog?q=X260001"
	search := func(path string) proto.CatalogResp {
		code, resp := h.do(http.MethodGet, path, token, nil)
		if code != http.StatusOK || !resp.Success {
			t.Fatalf("search %s: %d %s", path, code, resp.Message)
		}
		var matches proto.CatalogResp
		h.into(resp, &matches)
		return matches
	}
	if err := os.Mkdir(filepath.Join(root, "X260001"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "X260001.pdf"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	before := search(keyword)
	if len(before.Items) != 0 {
		t.Fatalf("ordinary search must only read its indexed snapshot, got %+v", before.Items)
	}
	matches := search(keyword + "&refresh=1")
	deadline := time.Now().Add(3 * time.Second)
	for len(matches.Items) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		matches = search(keyword)
	}
	if matches.Rev <= before.Rev || len(matches.Items) != 2 ||
		matches.Items[0].Name != "X260001" || !matches.Items[0].IsDir ||
		matches.Items[1].Name != "X260001.pdf" || matches.Items[1].IsDir {
		t.Fatalf("refresh did not pick up the new folder and file: %+v", matches)
	}
}

func TestUnauthenticatedIsRejected(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	if code, _ := h.do(http.MethodGet, "/api/shares", "", nil); code != http.StatusUnauthorized {
		t.Errorf("无令牌访问应返回 401，得到 %d", code)
	}
	if code, _ := h.do(http.MethodGet, "/api/shares", "乱填的令牌", nil); code != http.StatusForbidden {
		t.Errorf("错令牌应返回 403，得到 %d", code)
	}
}

func TestPendingDeviceCannotAccess(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	secret := store.NewSecret()
	code, resp := h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": "d1", "machine": "PC", "user": "u", "secret": secret,
	})
	if code != http.StatusOK {
		t.Fatalf("注册应成功: %d", code)
	}
	var rr proto.RegisterResp
	h.into(resp, &rr)
	if rr.Status != "pending" || rr.Token != "" {
		t.Errorf("新设备应为 pending 且不发令牌: %+v", rr)
	}
	// 未批准时令牌不可用
	code, r2 := h.do(http.MethodGet, "/api/shares", secret, nil)
	if code != http.StatusForbidden || !strings.Contains(r2.Message, "批准") {
		t.Errorf("未批准设备应被挡下并提示等待批准: %d %q", code, r2.Message)
	}
}

func TestRegisterStoresAccountWhilePending(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	secret := store.NewSecret()
	code, resp := h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": "pc-acc", "machine": "PC", "user": "u", "secret": secret,
		"accountName": "张三", "identity": h.identity(88, "张三"),
	})
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("带账号注册应成功: %d %s", code, resp.Message)
	}
	d, err := h.st.DeviceByID("pc-acc")
	if err != nil || d.VerifiedAccountID() != 88 || d.AccountName != "张三" || d.Status != "pending" {
		t.Fatalf("pending 也应记下验过的本站账号: %+v %v", d, err)
	}
	code, resp = h.do(http.MethodGet, "/api/admin/devices", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("devices: %d %s", code, resp.Message)
	}
	var list []proto.Device
	h.into(resp, &list)
	if len(list) != 1 || list[0].AccountID != 88 || list[0].AccountName != "张三" || list[0].DisplayName != "张三" {
		t.Fatalf("权限页应带账号: %+v", list)
	}
	code, resp = h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": "pc-acc", "machine": "PC2", "user": "u2", "secret": secret,
		"accountName": "李四",
	})
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("pending 重复注册应成功: %d %s", code, resp.Message)
	}
	d, err = h.st.DeviceByID("pc-acc")
	if err != nil || d.Status != "pending" || d.AccountName != "李四" || d.Machine != "PC2" {
		t.Fatalf("pending 重复注册应刷新资料: %+v %v", d, err)
	}
}

func TestSharesFilteredByPermission(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	shA := h.makeShare("A公司")
	h.makeShare("B公司")

	tok := h.approvedDevice("d1", map[string]store.Perm{shA.ID: {Download: true}})
	_, resp := h.do(http.MethodGet, "/api/shares", tok, nil)
	var shares []proto.Share
	h.into(resp, &shares)
	if len(shares) != 1 || shares[0].Name != "A公司" {
		t.Fatalf("只应看到有权限的共享，得到 %+v", shares)
	}
	if shares[0].Dir == "" {
		t.Fatalf("共享应带磁盘目录名 dir，得到 %+v", shares[0])
	}
	if !shares[0].CanDownload || shares[0].CanUpload || shares[0].CanCreateProject || shares[0].CanDelete || shares[0].CanMove {
		t.Errorf("权限标记不对: %+v", shares[0])
	}

	// 管理员看得到全部
	_, resp2 := h.do(http.MethodGet, "/api/shares", h.admTok, nil)
	var all []proto.Share
	h.into(resp2, &all)
	if len(all) != 2 {
		t.Errorf("管理员应看到全部共享，得到 %d 个", len(all))
	}
}

func TestUserRenameProjectPermissions(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	creator := h.approvedDevice("creator", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	other := h.approvedDevice("other", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	delTok := h.approvedDevice("del", map[string]store.Perm{sh.ID: {Download: true, Upload: true, Delete: true}})

	code, resp := h.do(http.MethodPost, "/api/projects", creator, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "原项目", Categories: []string{"初审"},
	})
	if code != http.StatusOK {
		t.Fatalf("建项目失败: %d %s", code, resp.Message)
	}
	var p proto.Project
	h.into(resp, &p)
	if !p.CanRename {
		t.Fatal("创建人建项目后应能改名")
	}
	got, err := h.st.ProjectByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CreatedByID != "creator" {
		t.Fatalf("应记下创建设备 ID，得到 %q", got.CreatedByID)
	}

	_, listResp := h.do(http.MethodGet, "/api/projects?shareId="+sh.ID, other, nil)
	var others []proto.Project
	h.into(listResp, &others)
	if len(others) != 1 || others[0].CanRename {
		t.Fatalf("无删除权的其他人不应能改名: %+v", others)
	}
	_, listDel := h.do(http.MethodGet, "/api/projects?shareId="+sh.ID, delTok, nil)
	var dels []proto.Project
	h.into(listDel, &dels)
	if len(dels) != 1 || !dels[0].CanRename {
		t.Fatalf("有删除权的人应能改名: %+v", dels)
	}

	code, resp = h.do(http.MethodPost, "/api/projects/rename", other, proto.RenameProjectReq{ID: p.ID, Name: "别人改"})
	if code != http.StatusForbidden {
		t.Fatalf("无删除权的其他人改名应 403，得到 %d %s", code, resp.Message)
	}

	code, resp = h.do(http.MethodPost, "/api/projects/rename", creator, proto.RenameProjectReq{ID: p.ID, Name: "创建人改"})
	if code != http.StatusOK {
		t.Fatalf("创建人应能改名: %d %s", code, resp.Message)
	}
	var renamed proto.Project
	h.into(resp, &renamed)
	if renamed.Name != "创建人改" || !renamed.CanRename {
		t.Fatalf("改名结果不对: %+v", renamed)
	}

	code, resp = h.do(http.MethodPost, "/api/projects/rename", delTok, proto.RenameProjectReq{ID: p.ID, Name: "删除权改"})
	if code != http.StatusOK {
		t.Fatalf("有删除权应能改名: %d %s", code, resp.Message)
	}

	oldTok := h.approvedDevice("legacy", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	legacy, err := h.st.CreateProject(sh.ID, "旧项目", []string{"初审"}, "PC-legacy")
	if err != nil {
		t.Fatal(err)
	}
	if legacy.CreatedByID != "" {
		t.Fatal("旧创建路径不应写 CreatedByID")
	}
	code, resp = h.do(http.MethodPost, "/api/projects/rename", oldTok, proto.RenameProjectReq{ID: legacy.ID, Name: "旧项目新名"})
	if code != http.StatusOK {
		t.Fatalf("旧项目应按显示名认出创建人: %d %s", code, resp.Message)
	}

	code, resp = h.do(http.MethodPost, "/api/upload/init", creator, proto.UploadInitReq{
		ShareID: sh.ID, ProjectID: p.ID, Category: "初审", Name: "图.dwg", Size: 100,
	})
	if code != http.StatusOK {
		t.Fatalf("init 上传失败: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/projects/rename", creator, proto.RenameProjectReq{ID: p.ID, Name: "上传中改"})
	if code == http.StatusOK {
		t.Fatal("有进行中上传时改名应失败")
	}
	if !strings.Contains(resp.Message, "上传") {
		t.Errorf("应提示上传未完成，得到 %q", resp.Message)
	}
}

func TestDeleteProjectRequiresDeletePerm(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	p, err := h.st.CreateProject(sh.ID, "测试项目", []string{"初审"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	ro := h.approvedDevice("ro", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	code, resp := h.do(http.MethodDelete, "/api/projects?id="+p.ID, ro, nil)
	if code != http.StatusForbidden {
		t.Fatalf("无删除权应拒绝删项目: %d %s", code, resp.Message)
	}
	okTok := h.approvedDevice("del", map[string]store.Perm{sh.ID: {Download: true, Delete: true}})
	code, resp = h.do(http.MethodDelete, "/api/projects?id="+p.ID, okTok, nil)
	if code != http.StatusOK {
		t.Fatalf("有删除权应能删项目: %d %s", code, resp.Message)
	}
	if _, err := h.st.ProjectByID(p.ID); err == nil {
		t.Fatal("项目应已进回收站并从列表摘除")
	}
}

func TestMoveProjectPermissions(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	from := h.makeShare("公司甲")
	dest := h.makeShare("公司乙")
	p, err := h.st.CreateProject(from.ID, "外单位项目", []string{"初审"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	noMove := h.approvedDevice("nomove", map[string]store.Perm{
		from.ID: {Download: true, Upload: true, Delete: true},
		dest.ID: {Download: true, Upload: true},
	})
	code, resp := h.do(http.MethodPost, "/api/projects/move", noMove, proto.MoveProjectReq{
		ID: p.ID, DestShareID: dest.ID,
	})
	if code != http.StatusForbidden {
		t.Fatalf("仅有删除权应拒绝移动: %d %s", code, resp.Message)
	}
	_, shareResp := h.do(http.MethodGet, "/api/shares", noMove, nil)
	var visible []proto.Share
	h.into(shareResp, &visible)
	for _, sh := range visible {
		if sh.ID == from.ID && sh.CanMove {
			t.Fatal("只有删除权时不应下发可移动")
		}
	}
	noUp := h.approvedDevice("noup", map[string]store.Perm{
		from.ID: {Download: true, Move: true},
		dest.ID: {Download: true, Upload: false},
	})
	code, resp = h.do(http.MethodPost, "/api/projects/move", noUp, proto.MoveProjectReq{
		ID: p.ID, DestShareID: dest.ID,
	})
	if code != http.StatusForbidden {
		t.Fatalf("目标无上传权应拒绝: %d %s", code, resp.Message)
	}
	okTok := h.approvedDevice("ok", map[string]store.Perm{
		from.ID: {Download: true, Move: true},
		dest.ID: {Download: true, Upload: true},
	})
	code, resp = h.do(http.MethodPost, "/api/projects/move", okTok, proto.MoveProjectReq{
		ID: p.ID, DestShareID: dest.ID,
	})
	if code != http.StatusOK {
		t.Fatalf("移动失败: %d %s", code, resp.Message)
	}
	got, err := h.st.ProjectByID(p.ID)
	if err != nil || got.ShareID != dest.ID {
		t.Fatalf("归属未改: %+v %v", got, err)
	}
}

func TestAdminListDevicesReturnsDeletePerm(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	shA := h.makeShare("扫描资料")
	shB := h.makeShare("示例公司甲")
	h.approvedDevice("pc1", map[string]store.Perm{
		shA.ID: {Download: true, Upload: true},
		shB.ID: {Download: true, Upload: true, Delete: true, Move: true},
	})
	code, resp := h.do(http.MethodGet, "/api/admin/devices", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("devices: %d %s", code, resp.Message)
	}
	var list []proto.Device
	h.into(resp, &list)
	if len(list) != 1 {
		t.Fatalf("应有 1 台设备: %+v", list)
	}
	if list[0].Perms[shA.ID].Delete {
		t.Fatal("扫描资料不应带回删除权")
	}
	if !list[0].Perms[shB.ID].Download || !list[0].Perms[shB.ID].Upload || !list[0].Perms[shB.ID].Delete || !list[0].Perms[shB.ID].Move {
		t.Fatalf("示例公司甲应带回下载/上传/删除/移动: %+v", list[0].Perms[shB.ID])
	}
	if list[0].Perms[shA.ID].Move {
		t.Fatal("未授予的移动权不应带回")
	}
}

func TestSetProfileShowsAccountNameOnDevices(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	tok := h.approvedDevice("pc1", nil)
	code, resp := h.do(http.MethodPost, "/api/profile", tok, map[string]string{"name": "测试用户丙"})
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("上报姓名失败: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/admin/devices", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("devices: %d %s", code, resp.Message)
	}
	var list []proto.Device
	h.into(resp, &list)
	if len(list) != 1 || list[0].DisplayName != "测试用户丙" {
		t.Fatalf("权限页应显示账号姓名: %+v", list)
	}
	code, resp = h.do(http.MethodPost, "/api/profile", tok, map[string]string{"name": ""})
	if code == http.StatusOK && resp.Success {
		t.Fatal("空姓名应拒绝")
	}
}

func TestReadOnlyDeviceCannotCreateProjectOrUpload(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("ro", map[string]store.Perm{sh.ID: {Download: true}})

	code, resp := h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "新项目", Categories: []string{"初审"},
	})
	if code != http.StatusForbidden {
		t.Errorf("只读设备建项目应被拒: %d %s", code, resp.Message)
	}

	// 管理员建好项目后，只读设备也不能往里传
	p, err := h.st.CreateProject(sh.ID, "项目1", []string{"初审"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	code, _ = h.do(http.MethodPost, "/api/upload/init", tok, proto.UploadInitReq{
		ShareID: sh.ID, ProjectID: p.ID, Category: "初审", Name: "a.txt", Size: 3,
	})
	if code != http.StatusForbidden {
		t.Errorf("只读设备上传应被拒，得到 %d", code)
	}
}

func TestNoPermissionShareIsInvisibleAndInaccessible(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	shA := h.makeShare("A公司")
	shB := h.makeShare("B公司")
	pB, err := h.st.CreateProject(shB.ID, "机密项目", []string{"初审"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("d1", map[string]store.Perm{shA.ID: {Download: true, Upload: true}})

	// 直接拿 B 公司的项目 ID 去列文件，必须被拒
	code, _ := h.do(http.MethodGet,
		"/api/files?projectId="+pB.ID+"&category=初审", tok, nil)
	if code != http.StatusForbidden && code != http.StatusBadRequest {
		t.Errorf("越权访问其他共享的项目应被拒，得到 %d", code)
	}
	// 列 B 公司项目也要被拒
	code, _ = h.do(http.MethodGet, "/api/projects?shareId="+shB.ID, tok, nil)
	if code != http.StatusForbidden {
		t.Errorf("越权列项目应被拒，得到 %d", code)
	}
}

// ---------------------------------------------------------------------------
// 上传下载全链路
// ---------------------------------------------------------------------------

// uploadViaHTTP 走完整的 init/chunk/done 三步。
func (h *harness) uploadViaHTTP(tok string, sh *store.Share, p *store.Project, cat, name string, data []byte, overwrite bool) proto.UploadDoneResp {
	h.t.Helper()
	code, resp := h.do(http.MethodPost, "/api/upload/init", tok, proto.UploadInitReq{
		ShareID: sh.ID, ProjectID: p.ID, Category: cat, Name: name, Size: int64(len(data)),
	})
	if code != http.StatusOK {
		h.t.Fatalf("upload/init 失败: %d %s", code, resp.Message)
	}
	var init proto.UploadInitResp
	h.into(resp, &init)

	sent := map[int]bool{}
	for _, i := range init.Received {
		sent[i] = true
	}
	for i := 0; i < init.Chunks; i++ {
		if sent[i] {
			continue
		}
		lo := i * init.ChunkSize
		hi := lo + init.ChunkSize
		if hi > len(data) {
			hi = len(data)
		}
		url := fmt.Sprintf("%s/api/upload/chunk?uploadId=%s&index=%d", h.srv.URL, init.UploadID, i)
		req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(data[lo:hi]))
		req.Header.Set("Authorization", "Bearer "+tok)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			h.t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			h.t.Fatalf("第 %d 块上传失败: %d", i, r.StatusCode)
		}
	}

	code, resp = h.do(http.MethodPost, "/api/upload/done", tok, map[string]any{
		"uploadId": init.UploadID, "overwrite": overwrite,
	})
	if code != http.StatusOK {
		h.t.Fatalf("upload/done 失败: %d %s", code, resp.Message)
	}
	var done proto.UploadDoneResp
	h.into(resp, &done)
	return done
}

func TestUploadDownloadRoundTripOverHTTP(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})

	_, resp := h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "示例工程三期", Categories: []string{"初审"},
	})
	var p proto.Project
	h.into(resp, &p)
	proj, err := h.st.ProjectByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 跨两块的文件，验证分块拼接
	data := bytes.Repeat([]byte("品茗项目资料"), 900000)[:store.ChunkSize+5000]
	done := h.uploadViaHTTP(tok, sh, proj, "初审", "施工图.dwg", data, true)
	if !done.OK || done.Name != "施工图.dwg" {
		t.Fatalf("上传结果不对: %+v", done)
	}

	// 列文件
	_, resp = h.do(http.MethodGet, "/api/files?projectId="+p.ID+"&category=初审", tok, nil)
	var files []proto.FileItem
	h.into(resp, &files)
	if len(files) != 1 || files[0].Size != int64(len(data)) {
		t.Fatalf("文件列表不对: %+v", files)
	}

	// 完整下载
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/download?f="+files[0].ID, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !bytes.Equal(got, data) {
		t.Errorf("下载内容与上传不一致：收到 %d 字节，应为 %d", len(got), len(data))
	}
	// 中文文件名必须走 RFC 5987
	if cd := r.Header.Get("Content-Disposition"); !strings.Contains(cd, "filename*=UTF-8''") {
		t.Errorf("中文文件名应使用 filename*，得到 %q", cd)
	}
}

func TestDownloadSupportsRange(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("0123456789abcdefghij")
	h.uploadViaHTTP(tok, sh, proj, "初审", "a.bin", data, true)

	fileID := store.EncodeFileID(sh.ID, proj.ID, "初审", "a.bin")
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/download?f="+fileID, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Range", "bytes=10-14")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusPartialContent {
		t.Fatalf("Range 请求应返回 206，得到 %d", r.StatusCode)
	}
	got, _ := io.ReadAll(r.Body)
	if string(got) != "abcde" {
		t.Errorf("Range 内容不对: %q", got)
	}
}

func TestUploadRejectsExecutable(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	// 申请阶段就该被拦，不用等文件传完
	code, resp := h.do(http.MethodPost, "/api/upload/init", tok, proto.UploadInitReq{
		ShareID: sh.ID, ProjectID: proj.ID, Category: "初审", Name: "木马.exe", Size: 100,
	})
	if code != http.StatusForbidden {
		t.Fatalf("可执行文件应在申请阶段被拦，得到 %d", code)
	}
	if !strings.Contains(resp.Message, "可执行") {
		t.Errorf("拦截原因应说明是可执行文件，得到 %q", resp.Message)
	}
}

func TestVersionsListedAndRestoredOverHTTP(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	h.asOwner("d1")
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	h.uploadViaHTTP(tok, sh, proj, "初审", "说明.txt", []byte("第一版"), true)
	h.uploadViaHTTP(tok, sh, proj, "初审", "说明.txt", []byte("第二版内容"), true)

	fileID := store.EncodeFileID(sh.ID, proj.ID, "初审", "说明.txt")
	_, resp := h.do(http.MethodGet, "/api/versions?f="+fileID, tok, nil)
	var vers []proto.VersionItem
	h.into(resp, &vers)
	if len(vers) != 1 {
		t.Fatalf("应有 1 个历史版本，得到 %d", len(vers))
	}

	code, resp := h.do(http.MethodPost, "/api/versions/restore", tok,
		map[string]any{"versionId": vers[0].ID})
	if code != http.StatusOK {
		t.Fatalf("还原失败: %d %s", code, resp.Message)
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/download?f="+fileID, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	r, _ := http.DefaultClient.Do(req)
	got, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(got) != "第一版" {
		t.Errorf("还原后内容应为第一版，得到 %q", got)
	}
}

func TestAdminEndpointsRequireAdminToken(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	h.st.Audit(store.AuditEntry{Who: "测", Action: "upload", Target: "t"})

	for _, path := range []string{
		"/api/admin/status", "/api/admin/devices", "/api/admin/settings", "/api/admin/audit",
		"/api/admin/audit/export", "/api/admin/sidecar-caps",
	} {
		if code, _ := h.do(http.MethodGet, path, tok, nil); code != http.StatusForbidden {
			t.Errorf("普通设备访问 %s 应被拒，得到 %d", path, code)
		}
		if code, _ := h.do(http.MethodGet, path, h.admTok, nil); code != http.StatusOK {
			t.Errorf("管理员访问 %s 应放行，得到 %d", path, code)
		}
	}
}

func TestAuditRecordsUploadAndDownload(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	h.uploadViaHTTP(tok, sh, proj, "初审", "a.txt", []byte("hello"), true)

	entries := h.st.ReadAudit("", 50)
	found := false
	for _, e := range entries {
		if e.Action == "upload" && strings.HasSuffix(e.Target, "a.txt") {
			found = true
			if e.Bytes != 5 {
				t.Errorf("审计里的字节数不对: %d", e.Bytes)
			}
		}
	}
	if !found {
		t.Errorf("上传必须留下审计记录，现有: %+v", entries)
	}

	code, resp := h.do(http.MethodGet, "/api/admin/audit/export", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("导出审计失败: %d %s", code, resp.Message)
	}
	var exp struct {
		Month   string `json:"month"`
		Content string `json:"content"`
	}
	h.into(resp, &exp)
	if !strings.Contains(exp.Content, "a.txt") {
		t.Errorf("导出内容应含上传记录，得到 %s", exp.Content)
	}
	code, resp = h.do(http.MethodGet, "/api/admin/audit?month=&limit=50", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("audit: %d %s", code, resp.Message)
	}
	var page proto.AuditPage
	h.into(resp, &page)
	if page.Dir == "" || page.File == "" {
		t.Fatalf("审计页应带回目录和文件名: %+v", page)
	}
	if page.Lines < 1 {
		t.Fatalf("审计页应带回文件行数: %+v", page)
	}
	if page.State != store.AuditStateOK {
		t.Errorf("上传后 state 应为 ok，得到 %q", page.State)
	}
	if page.WriteError != "" {
		t.Errorf("写入成功不应有 writeError: %s", page.WriteError)
	}
	found = false
	for _, e := range page.Entries {
		if e.Action == "upload" && strings.HasSuffix(e.Target, "a.txt") {
			found = true
		}
	}
	if !found {
		t.Fatalf("审计页应列出上传: %+v", page.Entries)
	}
}

func TestCircuitBreakerSuspendsDevice(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("bad", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}

	// 连续覆盖同一批文件，触发「批量加密回写」熔断。
	// 每次改变大小，确保是新会话而不是命中续传。
	blockedAt := -1
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("f%d.txt", i%3)
		size := int64(10 + i)
		code, initResp := h.do(http.MethodPost, "/api/upload/init", tok, proto.UploadInitReq{
			ShareID: sh.ID, ProjectID: proj.ID, Category: "初审", Name: name, Size: size,
		})
		if code == http.StatusForbidden {
			blockedAt = i
			break
		}
		var init proto.UploadInitResp
		h.into(initResp, &init)

		url := fmt.Sprintf("%s/api/upload/chunk?uploadId=%s&index=0", h.srv.URL, init.UploadID)
		req, _ := http.NewRequest(http.MethodPost, url,
			bytes.NewReader(bytes.Repeat([]byte("x"), int(size))))
		req.Header.Set("Authorization", "Bearer "+tok)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		h.do(http.MethodPost, "/api/upload/done", tok,
			map[string]any{"uploadId": init.UploadID, "overwrite": true})
	}
	if blockedAt < 0 {
		t.Fatal("40 次批量覆盖后仍未熔断，阈值形同虚设")
	}

	d, err := h.st.DeviceByID("bad")
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "suspended" {
		t.Fatalf("批量覆盖应触发熔断冻结，当前状态 %s（第 %d 次被拒）", d.Status, blockedAt)
	}
	if !strings.Contains(d.Note, "覆盖") {
		t.Errorf("熔断原因应记录下来: %q", d.Note)
	}
	// 冻结后令牌立即失效
	code, resp := h.do(http.MethodGet, "/api/shares", tok, nil)
	if code != http.StatusForbidden || !strings.Contains(resp.Message, "冻结") {
		t.Errorf("冻结后应立即拒绝访问: %d %q", code, resp.Message)
	}
}

func TestRefreshNamesRequiresPanelToken(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	if err := h.st.UpdateSettings(func(st *store.Settings) {
		st.PanelBase = "https://zero.example"
		st.NetworkID = "1234567890abcdef"
	}); err != nil {
		t.Fatal(err)
	}
	code, resp := h.do(http.MethodPost, "/api/admin/refresh-names", h.admTok, struct{}{})
	if code != http.StatusBadRequest || !strings.Contains(resp.Message, "令牌") {
		t.Fatalf("只填地址应提示缺令牌: %d %q", code, resp.Message)
	}
}

func TestAdminRenameShareAndProject(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	code, resp := h.do(http.MethodPost, "/api/admin/shares", h.admTok, map[string]any{
		"name": "扫描资料", "categories": []string{"合同存档"}, "keepVer": 3,
	})
	if code != http.StatusOK {
		t.Fatalf("建共享失败: %d %s", code, resp.Message)
	}
	var sh store.Share
	h.into(resp, &sh)
	p, err := h.st.CreateProject(sh.ID, "扫描资料", []string{"合同存档"}, "测")
	if err != nil {
		t.Fatal(err)
	}
	code, resp = h.do(http.MethodPost, "/api/admin/projects/rename", h.admTok, map[string]any{
		"id": p.ID, "name": "现场扫描",
	})
	if code != http.StatusOK {
		t.Fatalf("改项目名失败: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/admin/shares/rename", h.admTok, map[string]any{
		"id": sh.ID, "name": "资料库",
	})
	if code != http.StatusOK {
		t.Fatalf("改共享名失败: %d %s", code, resp.Message)
	}
	got, err := h.st.ShareByID(sh.ID)
	if err != nil || got.Name != "资料库" {
		t.Fatalf("共享名未落盘: %+v %v", got, err)
	}
}

func TestAdminReorderShares(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	var ids []string
	for _, name := range []string{"甲共享", "乙共享", "丙共享"} {
		code, resp := h.do(http.MethodPost, "/api/admin/shares", h.admTok, map[string]any{
			"name": name, "categories": []string{"初审"}, "keepVer": 3,
		})
		if code != http.StatusOK {
			t.Fatalf("建共享 %s 失败: %d %s", name, code, resp.Message)
		}
		var sh store.Share
		h.into(resp, &sh)
		ids = append(ids, sh.ID)
	}
	order := []string{ids[2], ids[0], ids[1]}
	code, resp := h.do(http.MethodPost, "/api/admin/shares/reorder", h.admTok, map[string]any{
		"ids": order,
	})
	if code != http.StatusOK {
		t.Fatalf("排序失败: %d %s", code, resp.Message)
	}
	got := h.st.ListShares()
	if len(got) != 3 || got[0].ID != ids[2] || got[1].ID != ids[0] || got[2].ID != ids[1] {
		t.Fatalf("顺序未按接口保存: %+v", got)
	}
}

func TestApproveWithoutPanelStillSucceeds(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	secret := store.NewSecret()
	h.do(http.MethodPost, "/api/register", "", map[string]any{
		"deviceId": "pc1", "machine": "PC1", "user": "u", "secret": secret,
	})
	code, resp := h.do(http.MethodPost, "/api/admin/devices/status", h.admTok, map[string]any{
		"id": "pc1", "status": "approved",
	})
	if code != http.StatusOK {
		t.Fatalf("未配面板时批准也应成功: %d %s", code, resp.Message)
	}
	var extra map[string]any
	h.into(resp, &extra)
	if extra["warn"] == nil || extra["warn"] == "" {
		t.Error("未配面板时应带回 warn，不能假装同步成功")
	}
}

func TestNoCreateShareBlocksProjectButAllowsUpload(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("扫描资料")
	if _, err := h.st.SetShareNoCreate(sh.ID, true); err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("scan", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})

	code, resp := h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "不该建", Categories: []string{"初审"},
	})
	if code != http.StatusForbidden || !strings.Contains(resp.Message, "不允许新建") {
		t.Fatalf("禁止新建应被拒: %d %s", code, resp.Message)
	}

	p, err := h.st.CreateProject(sh.ID, "已有项目", []string{"初审"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	done := h.uploadViaHTTP(tok, sh, p, "初审", "扫描件.pdf", []byte("pdf"), true)
	if !done.OK {
		t.Fatalf("禁止新建仍应能上传: %+v", done)
	}

	_, sharesResp := h.do(http.MethodGet, "/api/shares", tok, nil)
	var shares []proto.Share
	h.into(sharesResp, &shares)
	if len(shares) != 1 || shares[0].CanCreateProject || !shares[0].NoCreate || !shares[0].CanUpload {
		t.Fatalf("共享标记: %+v", shares)
	}
}

func TestUploadWithoutDeleteCannotRemoveFile(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	p, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	upTok := h.approvedDevice("up", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	h.uploadViaHTTP(upTok, sh, p, "初审", "a.txt", []byte("hi"), true)
	fileID := store.EncodeFileID(sh.ID, p.ID, "初审", "a.txt")

	code, resp := h.do(http.MethodDelete, "/api/files?f="+fileID, upTok, nil)
	if code != http.StatusForbidden || !strings.Contains(resp.Message, "删除权限") {
		t.Fatalf("无删除权应被拒: %d %s", code, resp.Message)
	}

	delTok := h.approvedDevice("del", map[string]store.Perm{sh.ID: {Download: true, Upload: true, Delete: true}})
	code, resp = h.do(http.MethodDelete, "/api/files?f="+fileID, delTok, nil)
	if code != http.StatusOK {
		t.Fatalf("有删除权应能删: %d %s", code, resp.Message)
	}
}

func TestMoveFileAPI(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	p, err := h.st.CreateProject(sh.ID, "P", []string{"初审", "终审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	ro := h.approvedDevice("ro", map[string]store.Perm{sh.ID: {Download: true}})
	up := h.approvedDevice("up", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	h.uploadViaHTTP(up, sh, p, "初审", "a.doc", []byte("doc"), true)
	fileID := store.EncodeFileID(sh.ID, p.ID, "初审", "a.doc")

	code, resp := h.do(http.MethodPost, "/api/files/move", ro, proto.MoveFileReq{
		FileID: fileID, Category: "终审",
	})
	if code != http.StatusForbidden {
		t.Fatalf("只读不应能移动: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/files/move", up, proto.MoveFileReq{
		FileID: fileID, Category: "终审",
	})
	if code != http.StatusOK {
		t.Fatalf("有上传权应能移动: %d %s", code, resp.Message)
	}
	if _, err := os.Stat(filepath.Join(h.st.Root(), sh.Dir, p.Dir, "终审", "a.doc")); err != nil {
		t.Fatal("文件应已在终审")
	}
}

func TestAdminSetShareNoCreate(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("扫描资料")
	code, resp := h.do(http.MethodPost, "/api/admin/shares/nocreate", h.admTok, map[string]any{
		"id": sh.ID, "noCreate": true,
	})
	if code != http.StatusOK {
		t.Fatalf("设置失败: %d %s", code, resp.Message)
	}
	got, err := h.st.ShareByID(sh.ID)
	if err != nil || !got.NoCreate {
		t.Fatalf("未落盘: %+v %v", got, err)
	}
}

func TestScanShareHiddenWithoutFeatureHeader(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	proj := h.makeShare("A公司")
	ext := t.TempDir()
	scan, err := h.st.CreateScanShare("智谷扫描文件", ext)
	if err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("old", map[string]store.Perm{
		proj.ID: {Download: true, Move: true},
		scan.ID: {Download: true, Move: true},
	})
	code, resp := h.do(http.MethodGet, "/api/shares", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("shares: %d %s", code, resp.Message)
	}
	var list []proto.Share
	h.into(resp, &list)
	if len(list) != 1 || list[0].Name != "A公司" {
		t.Fatalf("旧客户端应只看到项目共享: %+v", list)
	}

	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/shares", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set(proto.FeatureHeader, proto.FeatureScan)
	httpResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer httpResp.Body.Close()
	var env proto.Resp
	_ = json.NewDecoder(httpResp.Body).Decode(&env)
	h.into(env, &list)
	if len(list) != 2 {
		t.Fatalf("新客户端应看到两个共享: %+v", list)
	}
	for _, sh := range list {
		if sh.ID == scan.ID && sh.CanMove {
			t.Fatal("扫描共享不应下发移动权")
		}
		if sh.ID == proj.ID && !sh.CanMove {
			t.Fatal("项目共享勾了移动权应下发 canMove")
		}
	}
}

func TestScanListAndMkdirAPI(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	ext := t.TempDir()
	sh, err := h.st.CreateScanShare("智谷扫描文件", ext)
	if err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("scanu", map[string]store.Perm{
		sh.ID: {Download: true, Upload: true},
	})
	code, resp := h.do(http.MethodPost, "/api/scan/mkdir", tok, proto.ScanMkdirReq{
		ShareID: sh.ID, Path: "", Name: "合同存档",
	})
	if code != http.StatusOK {
		t.Fatalf("mkdir: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodGet, "/api/scan/list?shareId="+sh.ID+"&path=", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, resp.Message)
	}
	var ents []proto.ScanEntry
	h.into(resp, &ents)
	if len(ents) != 1 || !ents[0].IsDir || ents[0].Name != "合同存档" {
		t.Fatalf("list: %+v", ents)
	}
	code, resp = h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "不该建",
	})
	if code == http.StatusOK {
		t.Fatal("扫描共享不能建项目")
	}
}

func TestScanMetadataBrowseAndOnDemandCountAPI(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	ext := t.TempDir()
	const folder = "档案2"
	for _, name := range []string{folder, "档案10"} {
		if err := os.Mkdir(filepath.Join(ext, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ext, folder, "record.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	sh, err := h.st.CreateScanShare("公司资料", ext)
	if err != nil {
		t.Fatal(err)
	}
	read := h.approvedDevice("scanread", map[string]store.Perm{sh.ID: {Download: true}})
	denied := h.approvedDevice("scandenied", nil)
	list := "/api/scan/list?shareId=" + sh.ID
	for _, suffix := range []string{"&metadata=1&order=name", "&metadata=1&q=" + url.QueryEscape("档案")} {
		code, resp := h.do(http.MethodGet, list+suffix, read, nil)
		if code != http.StatusOK {
			t.Fatalf("metadata list: %d %s", code, resp.Message)
		}
		var ents []proto.ScanEntry
		h.into(resp, &ents)
		if len(ents) != 2 || ents[0].Name != folder || ents[0].FileCount != 0 {
			t.Fatalf("expected natural order without counts: %+v", ents)
		}
	}
	count := "/api/scan/count?shareId=" + sh.ID + "&path=" + url.QueryEscape(folder)
	if code, _ := h.do(http.MethodGet, count, denied, nil); code != http.StatusForbidden {
		t.Fatalf("count without share permission: %d", code)
	}
	code, resp := h.do(http.MethodGet, count, read, nil)
	if code != http.StatusOK {
		t.Fatalf("count: %d %s", code, resp.Message)
	}
	var data struct {
		FileCount int `json:"fileCount"`
	}
	h.into(resp, &data)
	if data.FileCount != 1 {
		t.Fatalf("count result: %+v", data)
	}
}

func TestRecycleListAndRestoreByShareUser(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	p, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("u1", map[string]store.Perm{
		sh.ID: {Download: true, Upload: true, Delete: true},
	})
	other := h.approvedDevice("u2", map[string]store.Perm{
		sh.ID: {Download: true, Upload: true, Delete: true},
	})
	h.uploadViaHTTP(tok, sh, p, "初审", "a.txt", []byte("hi"), true)
	fileID := store.EncodeFileID(sh.ID, p.ID, "初审", "a.txt")
	code, resp := h.do(http.MethodDelete, "/api/files?f="+fileID, tok, nil)
	if code != http.StatusOK {
		t.Fatalf("delete: %d %s", code, resp.Message)
	}

	code, resp = h.do(http.MethodGet, "/api/recycle", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, resp.Message)
	}
	var mine []proto.RecycleItem
	h.into(resp, &mine)
	if len(mine) != 1 || !mine[0].CanRestore || !mine[0].CanPurge || mine[0].Name != "a.txt" {
		t.Fatalf("自己的回收站: %+v", mine)
	}

	code, resp = h.do(http.MethodGet, "/api/recycle", other, nil)
	if code != http.StatusOK {
		t.Fatalf("other list: %d %s", code, resp.Message)
	}
	var others []proto.RecycleItem
	h.into(resp, &others)
	if len(others) != 0 {
		t.Fatalf("同共享其他人不应看到别人删的: %+v", others)
	}

	code, resp = h.do(http.MethodPost, "/api/recycle/restore", other, map[string]string{"id": mine[0].ID})
	if code != http.StatusForbidden {
		t.Fatalf("别人不能还原: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodDelete, "/api/recycle?id="+mine[0].ID, other, nil)
	if code != http.StatusForbidden {
		t.Fatalf("别人不能彻底删除: %d %s", code, resp.Message)
	}

	code, resp = h.do(http.MethodGet, "/api/recycle", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("admin list: %d %s", code, resp.Message)
	}
	var adm []proto.RecycleItem
	h.into(resp, &adm)
	if len(adm) != 1 || !adm[0].CanRestore || !adm[0].CanPurge {
		t.Fatalf("管理端应看到全部: %+v", adm)
	}

	code, resp = h.do(http.MethodPost, "/api/recycle/restore", tok, map[string]string{"id": mine[0].ID})
	if code != http.StatusOK {
		t.Fatalf("restore: %d %s", code, resp.Message)
	}
	if _, err := os.Stat(filepath.Join(h.st.Root(), sh.Dir, p.Dir, "初审", "a.txt")); err != nil {
		t.Fatalf("还原后文件应在: %v", err)
	}

	h.do(http.MethodDelete, "/api/files?f="+fileID, tok, nil)
	code, resp = h.do(http.MethodGet, "/api/recycle", tok, nil)
	h.into(resp, &mine)
	if len(mine) != 1 {
		t.Fatalf("再删后应有一条: %+v", mine)
	}
	code, resp = h.do(http.MethodDelete, "/api/recycle?id="+mine[0].ID, tok, nil)
	if code != http.StatusOK {
		t.Fatalf("本人应能彻底删除: %d %s", code, resp.Message)
	}
	if len(h.st.ListRecycle()) != 0 {
		t.Fatal("彻底删除后应空")
	}
}

func TestListenAddrsAndRestart(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{Store: st, Version: "test", AdminToken: "t"})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	udpLn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	dport := udpLn.LocalAddr().(*net.UDPAddr).Port
	_ = udpLn.Close()
	if err := s.Start([]string{"127.0.0.1"}, port, dport); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	addrs := s.ListenAddrs()
	if len(addrs) != 1 || addrs[0] != "127.0.0.1" {
		t.Fatalf("ListenAddrs=%v", addrs)
	}
	got := s.Status()
	if len(got.ListenAddrs) != 1 || got.ListenIP != "127.0.0.1" {
		t.Fatalf("Status=%+v", got)
	}
	if err := s.RestartListen([]string{"127.0.0.1"}, port, dport); err != nil {
		t.Fatal(err)
	}
	if s.ListenIP() != "127.0.0.1" {
		t.Fatalf("Restart 后 ListenIP=%s", s.ListenIP())
	}
}

func TestSyncListenRecoversAdditionalAddress(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	occupied, err := net.Listen("tcp4", "127.0.0.2:0")
	if err != nil {
		t.Skipf("second loopback address unavailable: %v", err)
	}
	t.Cleanup(func() { _ = occupied.Close() })
	port := occupied.Addr().(*net.TCPAddr).Port
	s := New(Config{Store: st, Version: "test", AdminToken: "t"})
	if err := s.Start([]string{"127.0.0.1", "127.0.0.2"}, port, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	if addrs := s.ListenAddrs(); len(addrs) != 1 || addrs[0] != "127.0.0.1" {
		t.Fatalf("must advertise only the working listener: %v", addrs)
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncListen([]string{"127.0.0.1", "127.0.0.2"}, port); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	for _, ip := range []string{"127.0.0.1", "127.0.0.2"} {
		res, err := client.Get(fmt.Sprintf("http://%s:%d/api/hello", ip, port))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s returned %d", ip, res.StatusCode)
		}
	}
	if s.ListenIP() != "127.0.0.2" {
		t.Fatalf("expected new primary address, got %s", s.ListenIP())
	}
	if err := s.SyncListen([]string{"127.0.0.1"}, port); err != nil {
		t.Fatal(err)
	}
	if addrs := s.ListenAddrs(); len(addrs) != 1 || addrs[0] != "127.0.0.1" || s.ListenIP() != "127.0.0.1" {
		t.Fatalf("removed listener still advertised: %v, %s", addrs, s.ListenIP())
	}
}

func TestProjectRootMkdirUploadDeleteHTTP(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true, Delete: true}})
	_, resp := h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "根目录项目", Categories: []string{"初审"},
	})
	var p proto.Project
	h.into(resp, &p)

	code, resp := h.do(http.MethodPost, "/api/files/mkdir", tok, proto.CategoryMkdirReq{
		ProjectID: p.ID, Category: "", Path: "", Name: "自定义夹",
	})
	if code != http.StatusOK {
		t.Fatalf("项目根建夹: %d %s", code, resp.Message)
	}

	h.uploadViaHTTP(tok, sh, &store.Project{ID: p.ID}, "", "根.txt", []byte("root"), true)

	code, resp = h.do(http.MethodGet, "/api/files?projectId="+p.ID+"&category=", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("列项目根: %d %s", code, resp.Message)
	}
	var files []proto.FileItem
	h.into(resp, &files)
	var dirID, fileID string
	for _, f := range files {
		if f.IsDir && f.Name == "自定义夹" {
			dirID = f.ID
		}
		if !f.IsDir && f.Name == "根.txt" {
			fileID = f.ID
		}
	}
	if dirID == "" || fileID == "" {
		t.Fatalf("项目根应有文件夹和文件: %+v", files)
	}

	code, resp = h.do(http.MethodPost, "/api/files/rename", tok, proto.RenameFileReq{
		FileID: fileID, Name: "改名.txt",
	})
	if code != http.StatusOK {
		t.Fatalf("根文件改名: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/files/rename", tok, proto.RenameFileReq{
		FileID: dirID, Name: "新夹",
	})
	if code != http.StatusOK {
		t.Fatalf("根夹改名: %d %s", code, resp.Message)
	}

	code, resp = h.do(http.MethodGet, "/api/files?projectId="+p.ID+"&category=", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("改名后列根: %d %s", code, resp.Message)
	}
	h.into(resp, &files)
	dirID, fileID = "", ""
	for _, f := range files {
		if f.IsDir && f.Name == "新夹" {
			dirID = f.ID
		}
		if !f.IsDir && f.Name == "改名.txt" {
			fileID = f.ID
		}
	}
	if dirID == "" || fileID == "" {
		t.Fatalf("改名后应看到新夹和改名.txt: %+v", files)
	}

	code, resp = h.do(http.MethodDelete, "/api/files?f="+dirID, tok, nil)
	if code != http.StatusOK {
		t.Fatalf("删分类夹: %d %s", code, resp.Message)
	}
}

func TestSidecarHiddenFromFileListHTTP(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "测试项目", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	h.uploadViaHTTP(tok, sh, proj, "初审", "报告.doc", []byte("v1"), true)
	h.uploadViaHTTP(tok, sh, proj, "初审", "报告.doc", []byte("v22"), true)

	_, resp := h.do(http.MethodGet, "/api/files?projectId="+proj.ID+"&category=初审", tok, nil)
	var files []proto.FileItem
	h.into(resp, &files)
	if len(files) != 1 || files[0].Name != "报告.doc" {
		t.Fatalf("列表应只有最新原名: %+v", files)
	}

	_, resp = h.do(http.MethodGet, "/api/files?projectId="+proj.ID+"&category=", tok, nil)
	h.into(resp, &files)
	for _, f := range files {
		if f.Name == store.ActivityLogName || strings.Contains(f.Name, "(1)") {
			t.Fatalf("根列表不应出现操作记录或旁路: %+v", files)
		}
		if f.IsDir && f.Name == "初审" && f.FileCount != 1 {
			t.Fatalf("初审本层可见文件应为 1，得到 %d", f.FileCount)
		}
	}

	code, resp := h.do(http.MethodGet, "/api/files?projectId="+proj.ID+"&category=&q="+url.QueryEscape("报告"), tok, nil)
	if code != http.StatusOK {
		t.Fatalf("搜索: %d %s", code, resp.Message)
	}
	h.into(resp, &files)
	if len(files) != 1 || files[0].Name != "报告.doc" || files[0].RelPath != "初审" {
		t.Fatalf("项目根搜索应找到分类内文件: %+v", files)
	}

	code, resp = h.do(http.MethodPost, "/api/upload/init", tok, proto.UploadInitReq{
		ShareID: sh.ID, ProjectID: proj.ID, Category: "", Name: store.ActivityLogName, Size: 4,
	})
	if code == http.StatusOK {
		t.Fatalf("操作记录.txt 不应允许上传: %d %s", code, resp.Message)
	}
}

func TestSameContentUploadSkipsArchiveHTTP(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "测试项目", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("same-bytes")
	d1 := h.uploadViaHTTP(tok, sh, proj, "初审", "送审.gbq7", body, true)
	if d1.Archived {
		t.Fatal("首次上传不应归档")
	}
	d2 := h.uploadViaHTTP(tok, sh, proj, "初审", "送审.gbq7", body, true)
	if d2.Archived {
		t.Fatal("同内容再传 archived 应为 false")
	}
	logPath := filepath.Join(h.st.Root(), sh.Dir, proj.Dir, store.ActivityLogName)
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "修改重新上传") {
		t.Fatalf("同内容不应写修改重新上传: %s", text)
	}
	d3 := h.uploadViaHTTP(tok, sh, proj, "初审", "送审.gbq7", []byte("changed"), true)
	if !d3.Archived {
		t.Fatal("内容变化应归档")
	}
	raw, err = os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "修改重新上传") {
		t.Fatalf("内容变化应写修改重新上传: %s", raw)
	}
}

func TestSidecarCapHTTPAndAdminList(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	tok := h.approvedDevice("d1", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h.st.Root(), sh.Dir, proj.Dir, "初审")
	if err := os.WriteFile(filepath.Join(dir, "合同.doc"), []byte("cur"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= store.SidecarMaxIndex; i++ {
		if err := os.WriteFile(filepath.Join(dir, store.SidecarName("合同.doc", i)), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, resp := h.do(http.MethodPost, "/api/upload/init", tok, proto.UploadInitReq{
		ShareID: sh.ID, ProjectID: proj.ID, Category: "初审", Name: "合同.doc", Size: 4,
	})
	if code != http.StatusConflict || !strings.Contains(resp.Message, "上传上限") {
		t.Fatalf("满额 init: %d %s", code, resp.Message)
	}

	code, resp = h.do(http.MethodGet, "/api/admin/sidecar-caps", tok, nil)
	if code != http.StatusForbidden {
		t.Fatalf("普通设备应拒: %d", code)
	}
	code, resp = h.do(http.MethodGet, "/api/admin/sidecar-caps", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("管理员列表: %d %s", code, resp.Message)
	}
	var items []proto.SidecarCapItem
	h.into(resp, &items)
	if len(items) != 1 || items[0].Name != "合同.doc" || items[0].Sidecars != 9 {
		t.Fatalf("列表: %+v", items)
	}
}
