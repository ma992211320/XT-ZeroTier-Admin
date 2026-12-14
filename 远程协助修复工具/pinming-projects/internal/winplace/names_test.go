package winplace

import (
	"testing"

	"pinming-projects/internal/elevate"
)

func TestShortcutName(t *testing.T) {
	if got := ShortcutName("浙江祥庄"); got != "XT-浙江祥庄" {
		t.Fatalf("得到 %s", got)
	}
	if got := ShortcutName(`a/b:c`); got != "XT-a_b_c" {
		t.Fatalf("非法字符应替换，得到 %s", got)
	}
	if got := ShortcutName("   "); got != "XT-共享" {
		t.Fatalf("空名回落，得到 %s", got)
	}
}

func TestHandleElevatedUnknown(t *testing.T) {
	if HandleElevated(nil) {
		t.Fatal("nil 应返回 false")
	}
	if HandleElevated(&elevate.Task{Name: "nope"}) {
		t.Fatal("未知任务应返回 false")
	}
}

func TestLiveUNC(t *testing.T) {
	got := LiveUNC(17820, "浙江祥庄")
	if got != `\\127.0.0.1@17820\DavWWWRoot\浙江祥庄` {
		t.Fatalf("得到 %s", got)
	}
	if LiveUNC(0, "浙江祥庄") != "" || LiveUNC(17820, "  ") != "" {
		t.Fatal("无效参数应返回空")
	}
}
