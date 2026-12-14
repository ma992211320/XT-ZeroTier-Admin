package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeNameRejects(t *testing.T) {
	bad := []string{
		"", "   ", ".", "..",
		"../etc", `..\windows`, "a/b", `a\b`,
		"con", "CON", "con.txt", "NUL", "lpt1", "COM9.doc",
		"trail.", "a<b", "a>b", "a:b", `a"b`, "a|b", "a?b", "a*b",
		"ctrl\x01char", "tab\tchar",
		SysDir,
		strings.Repeat("长", MaxNameLen+1),
	}
	for _, s := range bad {
		if got, err := SanitizeName(s); err == nil {
			t.Errorf("SanitizeName(%q) 应当拒绝，却通过了并返回 %q", s, got)
		}
	}
}

func TestSanitizeNameAccepts(t *testing.T) {
	good := []string{
		"A公司", "示例工程三期", "初审", "报告存档",
		"施工图 2026-08-28.dwg", "合同（正式版）.pdf",
		"a.b.c.txt", "中标通知书-第1标段.docx",
		"contains~tilde", "带 空格 的 名字",
		strings.Repeat("长", MaxNameLen),
	}
	for _, s := range good {
		if _, err := SanitizeName(s); err != nil {
			t.Errorf("SanitizeName(%q) 应当通过，却报错 %v", s, err)
		}
	}
}

// 首尾空白按裁剪处理而不是报错：用户从表格里粘贴名字常常带空格，
// 裁掉比弹错更符合预期，裁完仍要过全部规则。
func TestSanitizeNameTrimsSurroundingSpace(t *testing.T) {
	got, err := SanitizeName("  示例工程三期  ")
	if err != nil || got != "示例工程三期" {
		t.Errorf("SanitizeName = %q, %v; want 示例工程三期", got, err)
	}
	if _, err := SanitizeName("  con  "); err == nil {
		t.Error("裁剪后命中保留名仍要拒绝")
	}
}

func TestSanitizeShareNameRejectsUnderscore(t *testing.T) {
	if _, err := SanitizeShareName("_系统"); err == nil {
		t.Error("共享名 _系统 必须被拒绝")
	}
	if _, err := SanitizeShareName("_随便什么"); err == nil {
		t.Error("下划线开头的共享名必须被拒绝，否则可能与系统目录抢命名空间")
	}
	if _, err := SanitizeShareName("A公司"); err != nil {
		t.Errorf("正常共享名不该被拒: %v", err)
	}
}

func TestSafeJoinContainment(t *testing.T) {
	root := filepath.Join("/tmp", "库")
	// 正常路径
	got, err := SafeJoin(root, "A公司", "示例工程三期", "初审", "图纸.dwg")
	if err != nil {
		t.Fatalf("正常路径应当通过: %v", err)
	}
	want := filepath.Join(root, "A公司", "示例工程三期", "初审", "图纸.dwg")
	if got != want {
		t.Errorf("SafeJoin = %q, want %q", got, want)
	}
	// 任何一段含穿越都必须失败
	for _, parts := range [][]string{
		{".."},
		{"A公司", ".."},
		{"A公司", "..", "..", "Windows"},
		{"A公司/../../etc"},
		{`A公司\..\..\etc`},
	} {
		if p, err := SafeJoin(root, parts...); err == nil {
			t.Errorf("SafeJoin(%v) 应当拒绝，却返回 %q", parts, p)
		}
	}
}

func TestUniqueName(t *testing.T) {
	taken := map[string]bool{"图纸.dwg": true, "图纸 (2).dwg": true}
	got := UniqueName("图纸.dwg", func(n string) bool { return taken[n] })
	if got != "图纸 (3).dwg" {
		t.Errorf("UniqueName = %q, want 图纸 (3).dwg", got)
	}
	if got := UniqueName("新文件.txt", func(string) bool { return false }); got != "新文件.txt" {
		t.Errorf("不冲突时应原样返回，得到 %q", got)
	}
	// 无扩展名
	taken2 := map[string]bool{"README": true}
	if got := UniqueName("README", func(n string) bool { return taken2[n] }); got != "README (2)" {
		t.Errorf("无扩展名时 UniqueName = %q, want README (2)", got)
	}
}

func TestFileIDRoundTrip(t *testing.T) {
	id := EncodeFileID("sh1", "pj1", "初审", "施工图 (最终).dwg")
	s, p, c, rel, n, err := DecodeFileID(id)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	if s != "sh1" || p != "pj1" || c != "初审" || rel != "" || n != "施工图 (最终).dwg" {
		t.Errorf("往返不一致: %q %q %q %q %q", s, p, c, rel, n)
	}
	if _, _, _, _, _, err := DecodeFileID("这不是base64!!!"); err == nil {
		t.Error("非法句柄必须被拒绝")
	}
}

func TestVersionIDRejectsPathInjection(t *testing.T) {
	fileID := EncodeFileID("sh1", "pj1", "初审", "a.txt")
	// 手工构造一个版本名里带路径穿越的句柄
	evil := EncodeVersionID(fileID, "../../../config.json")
	if _, _, err := DecodeVersionID(evil); err == nil {
		t.Error("版本名含路径分隔符时必须被拒绝")
	}
	ok := EncodeVersionID(fileID, "20260828-153000.txt")
	gotFile, gotVer, err := DecodeVersionID(ok)
	if err != nil {
		t.Fatalf("正常版本句柄解码失败: %v", err)
	}
	if gotFile != fileID || gotVer != "20260828-153000.txt" {
		t.Errorf("版本句柄往返不一致: %q %q", gotFile, gotVer)
	}
}
