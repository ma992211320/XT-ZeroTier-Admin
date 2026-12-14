package ztsetup

import (
	"testing"

	"pinming-projects/internal/elevate"
)

func TestIsNWID(t *testing.T) {
	if !IsNWID("1111111111000001") {
		t.Fatal("合法 16 位应通过")
	}
	if IsNWID("1111111111000001") {
		t.Fatal("必须小写")
	}
	if IsNWID("1111111111d2e5c") || IsNWID("") || IsNWID("zzzzzzzzzzzzzzzz") {
		t.Fatal("非法 ID 应拒绝")
	}
}

func TestMsiexecOK(t *testing.T) {
	for _, code := range []int{0, 3010, 1641} {
		if !MsiexecOK(code) {
			t.Fatalf("%d 应视为安装成功", code)
		}
	}
	if MsiexecOK(1603) || MsiexecOK(1) {
		t.Fatal("失败码不应放过")
	}
}

func TestAllowedPanelBase(t *testing.T) {
	if !AllowedPanelBase("https://zero.kj1001.top/", "") {
		t.Fatal("官方地址应允许")
	}
	if AllowedPanelBase("http://evil.example", "") {
		t.Fatal("http 应拒绝")
	}
	if AllowedPanelBase("https://evil.example", "") {
		t.Fatal("非白名单应拒绝")
	}
	if !AllowedPanelBase("https://panel.example.com", "https://panel.example.com/") {
		t.Fatal("已保存的 https 面板应允许")
	}
}

func TestHandleElevatedUnknown(t *testing.T) {
	if HandleElevated(&elevate.Task{Name: "nope", ResultPath: ""}) {
		t.Fatal("未知任务应返回 false")
	}
}

func TestClassifyPhases(t *testing.T) {
	if Classify(false, false, false, "") != PhaseMissing {
		t.Fatal("未安装应为 missing")
	}
	if Classify(true, true, false, "") != PhaseReady {
		t.Fatal("有受管 IP 应为 ready，不逼填网络 ID")
	}
	if Classify(true, false, true, "ACCESS_DENIED") != PhaseWaiting {
		t.Fatal("已加入未授权应为 waiting")
	}
	if Classify(true, false, true, "REQUESTING_CONFIGURATION") != PhaseWaiting {
		t.Fatal("正在要配置应为 waiting")
	}
	if Classify(true, false, false, "") != PhaseNeedJoin {
		t.Fatal("已装未加入应为 need-join")
	}
}

func TestParseNetStatus(t *testing.T) {
	line := "200 listnetworks 1111111111000001 name 00:11:22 ACCESS_DENIED PRIVATE"
	if parseNetStatus(line) != "ACCESS_DENIED" {
		t.Fatalf("应解析 ACCESS_DENIED，得到 %q", parseNetStatus(line))
	}
}

func TestParseAddress(t *testing.T) {
	got := ParseAddress("200 info abcdef0123 1.16.2 ONLINE")
	if got != "abcdef0123" {
		t.Fatalf("got %q", got)
	}
	if ParseAddress("no info here") != "" {
		t.Fatal("无 info 应空")
	}
}
