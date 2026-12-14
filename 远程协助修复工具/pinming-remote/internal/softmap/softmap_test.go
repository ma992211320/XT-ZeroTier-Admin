package softmap

import "testing"

// 内置 softid-map.json 带 UTF-8 BOM，必须能正常加载（防回归）。
func TestEmbeddedMapLoads(t *testing.T) {
	cases := map[string]string{
		"1":   "胜算预算浙江",
		"2":   "胜算概算",
		"19":  "精算审核软件",
		"261": "我材助手新版",
		"960": "算量",
		"961": "钢筋",
	}
	for id, want := range cases {
		if got := Name(id); got != want {
			t.Errorf("Name(%s) = %q, want %q", id, got, want)
		}
	}
	if got := Name("999999"); got != "未知软件（ID 999999）" {
		t.Errorf("未知 ID 文案错误，got %q", got)
	}
	if Name("261") != "我材助手新版" || Name("961") != "钢筋" {
		t.Error("261/961 不得被改成猜测名")
	}
}

func TestLocalMapDoesNotOverwrite(t *testing.T) {
	dst := map[string]string{"261": "我材助手新版", "961": "钢筋"}
	mergeJSON(dst, []byte(`{"261":"不该覆盖","357":"现场补的名"}`), false)
	if dst["261"] != "我材助手新版" {
		t.Errorf("local 不得覆盖已有名称，got %q", dst["261"])
	}
	if dst["357"] != "现场补的名" {
		t.Errorf("local 应补未知 ID，got %q", dst["357"])
	}
}
