package aclweb

import (
	"testing"

	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
)

// 网站下发的共享指令经进程内管理接口执行，结果和储存端界面上点的一样。
func TestApplyAdminShares(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := srv.New(srv.Config{Store: st, Version: "test", AdminToken: "ADM"})

	if err := ApplyAdmin(st, s, "share_create", map[string]any{
		"name": "A公司", "keepVer": 5, "categories": []any{"图纸"}, "types": []any{"市政"},
		"kind": "scan", "externalPath": `C:\Windows`,
	}); err != nil {
		t.Fatal(err)
	}
	shares := st.ListShares()
	if len(shares) != 1 || shares[0].Name != "A公司" || shares[0].IsScan() || shares[0].KeepVer != 5 {
		t.Fatalf("建共享结果不对: %+v", shares)
	}
	id := shares[0].ID
	if err := ApplyAdmin(st, s, "share_rename", map[string]any{"id": id, "name": "B公司"}); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAdmin(st, s, "share_nocreate", map[string]any{"id": id, "noCreate": true}); err != nil {
		t.Fatal(err)
	}
	sh, _ := st.ShareByID(id)
	if sh.Name != "B公司" || !sh.NoCreate {
		t.Fatalf("改名/禁止新建没生效: %+v", sh)
	}
	if err := ApplyAdmin(st, s, "share_rename", map[string]any{"id": "nope", "name": "x"}); err == nil {
		t.Fatal("不存在的共享应报错")
	}
	if err := ApplyAdmin(st, s, "share_delete", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	if len(st.ListShares()) != 0 {
		t.Fatal("共享没删掉")
	}
	if err := ApplyAdmin(st, s, "set_deputy", map[string]any{"account_id": float64(42), "on": true}); err == nil {
		t.Fatal("没在本机登录过的账号不能设副管理员")
	}
	if err := ApplyAdmin(st, s, "boom", nil); err == nil {
		t.Fatal("未知指令应报错")
	}
	if len(s.AdminProjects()) != 0 {
		t.Fatal("应没有项目")
	}
}
