package winsys

import (
	"runtime"
	"testing"
)

func TestOpenInExplorerRejectsEmpty(t *testing.T) {
	if runtime.GOOS != "windows" {
		if err := OpenInExplorer("somewhere"); err == nil {
			t.Fatal("非 Windows 上打开资源管理器应失败")
		}
		return
	}
	if err := OpenInExplorer(""); err == nil {
		t.Fatal("空路径应失败")
	}
}

func TestOpenFileAndRevealRejectEmpty(t *testing.T) {
	if err := OpenFile(""); err == nil {
		t.Fatal("空路径打开应失败")
	}
	if err := RevealFile(""); err == nil {
		t.Fatal("空路径定位应失败")
	}
	if runtime.GOOS != "windows" {
		if err := OpenFile("/tmp/x"); err == nil {
			t.Fatal("非 Windows 上 OpenFile 应失败")
		}
		if err := RevealFile("/tmp/x"); err == nil {
			t.Fatal("非 Windows 上 RevealFile 应失败")
		}
	}
}
