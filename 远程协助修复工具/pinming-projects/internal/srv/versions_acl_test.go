package srv

import (
	"net/http"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func TestMemberCannotSeeVersions(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("A公司")
	member := h.approvedDevice("mem", map[string]store.Perm{sh.ID: {Download: true, Upload: true}})
	proj, err := h.st.CreateProject(sh.ID, "P", []string{"初审"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	h.uploadViaHTTP(member, sh, proj, "初审", "说明.txt", []byte("第一版"), true)
	h.uploadViaHTTP(member, sh, proj, "初审", "说明.txt", []byte("第二版内容"), true)
	fileID := store.EncodeFileID(sh.ID, proj.ID, "初审", "说明.txt")

	code, resp := h.do(http.MethodGet, "/api/files?projectId="+proj.ID+"&category=初审", member, nil)
	if code != http.StatusOK {
		t.Fatalf("列文件失败: %d %s", code, resp.Message)
	}
	var files []proto.FileItem
	h.into(resp, &files)
	if len(files) != 1 || files[0].Versions != 0 {
		t.Fatalf("普通成员不应看到版本数: %+v", files)
	}

	code, resp = h.do(http.MethodGet, "/api/versions?f="+fileID, member, nil)
	if code != http.StatusForbidden || resp.Message != "只有管理员和副管理员可以查看历史版本" {
		t.Fatalf("普通成员列版本应 403，得到 %d %q", code, resp.Message)
	}

	_, adm := h.do(http.MethodGet, "/api/versions?f="+fileID, h.admTok, nil)
	var vers []proto.VersionItem
	h.into(adm, &vers)
	if len(vers) != 1 {
		t.Fatalf("管理员应看到 1 个历史版本，得到 %d", len(vers))
	}

	code, resp = h.do(http.MethodGet, "/api/versions/download?v="+vers[0].ID, member, nil)
	if code != http.StatusForbidden {
		t.Fatalf("普通成员下载版本应 403，得到 %d %q", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/versions/restore", member, map[string]any{"versionId": vers[0].ID})
	if code != http.StatusForbidden {
		t.Fatalf("普通成员还原版本应 403，得到 %d %q", code, resp.Message)
	}

	code, resp = h.do(http.MethodGet, "/api/files?projectId="+proj.ID+"&category=初审", h.admTok, nil)
	if code != http.StatusOK {
		t.Fatalf("管理员列文件失败: %d %s", code, resp.Message)
	}
	files = nil
	h.into(resp, &files)
	if len(files) != 1 || files[0].Versions != 1 {
		t.Fatalf("管理员应看到 1 个版本: %+v", files)
	}
}
