package aclweb

import (
	"testing"

	"pinming-projects/internal/store"
)

func TestApplyApprovePermsRevoke(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sh, err := st.CreateShare("资料", []string{"图"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	secret := store.NewSecret()
	if _, err := st.Register("dev-1", "PC", "u", "10.0.0.2", secret); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{
		"perms": map[string]any{
			sh.ID: map[string]any{"download": true, "upload": true, "delete": false},
		},
	}
	if err := Apply(st, "dev-1", "approve", payload); err != nil {
		t.Fatal(err)
	}
	d, err := st.DeviceByID("dev-1")
	if err != nil || d.Status != "approved" || !d.Can(sh.ID).Download || !d.Can(sh.ID).Upload || d.Can(sh.ID).Delete || d.Can(sh.ID).Move {
		t.Fatalf("批准后权限不对: %+v %v", d, err)
	}
	payload["perms"] = map[string]any{
		sh.ID: map[string]any{"download": true, "upload": false, "delete": true, "move": true},
	}
	if err := Apply(st, "dev-1", "set_perms", payload); err != nil {
		t.Fatal(err)
	}
	d, _ = st.DeviceByID("dev-1")
	if !d.Can(sh.ID).Download || d.Can(sh.ID).Upload || !d.Can(sh.ID).Delete || !d.Can(sh.ID).Move {
		t.Fatalf("改权限后不对: %+v", d.Can(sh.ID))
	}
	if err := Apply(st, "dev-1", "revoke", map[string]any{"note": "停用"}); err != nil {
		t.Fatal(err)
	}
	d, _ = st.DeviceByID("dev-1")
	if d.Status != "revoked" || d.Note != "停用" {
		t.Fatalf("吊销后不对: %+v", d)
	}
}

func TestApplyUnknownAndMissing(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(st, "nope", "approve", nil); err == nil {
		t.Fatal("不存在的设备应失败")
	}
	if err := Apply(st, "x", "explode", nil); err == nil {
		t.Fatal("未知指令应失败")
	}
}
