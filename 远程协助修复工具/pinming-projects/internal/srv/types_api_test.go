package srv

import (
	"net/http"
	"strings"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func TestCreateProjectRequiresTypeForTypedShare(t *testing.T) {
	h := newHarness(t)
	defer h.close()
	sh := h.makeShare("示例公司甲")
	if _, err := h.st.SetShareTypes(sh.ID, []string{"结算审核", "预算编制"}); err != nil {
		t.Fatal(err)
	}
	tok := h.approvedDevice("u1", map[string]store.Perm{sh.ID: {Download: true, Upload: true, Move: true}})
	code, resp := h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "旧客户端项目", Categories: []string{"初审"},
	})
	if code != http.StatusBadRequest || !strings.Contains(resp.Message, "升级用户端") {
		t.Fatalf("旧客户端新建应提示升级: %d %s", code, resp.Message)
	}
	code, resp = h.do(http.MethodPost, "/api/projects", tok, proto.CreateProjectReq{
		ShareID: sh.ID, Name: "测试", Categories: []string{"初审"}, Type: "结算审核",
	})
	if code != http.StatusOK {
		t.Fatalf("带类型应能建: %d %s", code, resp.Message)
	}
	var p proto.Project
	h.into(resp, &p)
	if p.Type != "结算审核" {
		t.Fatalf("回传应带类型: %+v", p)
	}

	code, resp = h.do(http.MethodPost, "/api/projects/"+p.ID+"/type", tok, proto.SetProjectTypeReq{
		ID: p.ID, Type: "预算编制",
	})
	if code != http.StatusOK {
		t.Fatalf("改类型: %d %s", code, resp.Message)
	}
	h.into(resp, &p)
	if p.Type != "预算编制" {
		t.Fatalf("改类型后: %+v", p)
	}

	code, resp = h.do(http.MethodGet, "/api/shares", tok, nil)
	if code != http.StatusOK {
		t.Fatal(resp.Message)
	}
	var shares []proto.Share
	h.into(resp, &shares)
	if len(shares) != 1 || len(shares[0].Types) != 2 {
		t.Fatalf("共享应带回业务类型: %+v", shares)
	}
}
