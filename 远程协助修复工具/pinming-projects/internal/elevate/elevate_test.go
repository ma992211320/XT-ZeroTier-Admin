package elevate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	got := ParseArgs([]string{`C:\x\client.exe`, Flag, "zt-install", `C:\Temp\r.json`, `C:\Temp\ZeroTier One.msi`, "1111111111000001"})
	if got == nil {
		t.Fatal("应解析出任务")
	}
	if got.Name != "zt-install" || got.ResultPath != `C:\Temp\r.json` {
		t.Fatalf("任务名/结果路径不对: %+v", got)
	}
	if len(got.Args) != 2 || got.Args[0] != `C:\Temp\ZeroTier One.msi` {
		t.Fatalf("参数不对: %+v", got.Args)
	}

	got = ParseArgs([]string{"client.exe", Flag, "zt-private", "/tmp/r.json"})
	if got == nil || got.Name != "zt-private" || len(got.Args) != 0 {
		t.Fatalf("无参数任务解析失败: %+v", got)
	}

	for _, argv := range [][]string{
		{"client.exe"},
		{"client.exe", "--help"},
		{"client.exe", Flag},
		{"client.exe", Flag, "zt-private"},
		{"client.exe", Flag, "", "/tmp/r.json"},
	} {
		if got := ParseArgs(argv); got != nil {
			t.Fatalf("%v 不应解析出任务，得到 %+v", argv, got)
		}
	}
}

func TestCommandLineQuotesPathsWithSpaces(t *testing.T) {
	line := commandLine("zt-install", `C:\Temp\r.json`, []string{`C:\Program Files\ZeroTier One.msi`, "1111111111000001"})
	want := `--elevated zt-install C:\Temp\r.json "C:\Program Files\ZeroTier One.msi" 1111111111000001`
	if line != want {
		t.Fatalf("参数串不对:\n得到 %s\n期望 %s", line, want)
	}
}

func TestWriteAndReadResult(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.json")
	if readResult(p) != nil {
		t.Fatal("文件不存在时应返回 nil")
	}
	if err := WriteResult(p, false, "已取消 UAC"); err != nil {
		t.Fatalf("写结果失败: %v", err)
	}
	r := readResult(p)
	if r == nil || r.Ok || r.Message != "已取消 UAC" {
		t.Fatalf("读结果不对: %+v", r)
	}

	if err := os.WriteFile(p, []byte(`{"ok":tru`), 0o644); err != nil {
		t.Fatal(err)
	}
	if readResult(p) != nil {
		t.Fatal("不完整 JSON 应视为未就绪")
	}
}

func TestWaitResult(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.json")
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = WriteResult(p, true, "安装完成")
	}()
	r, err := waitResult(p, 3*time.Second)
	if err != nil {
		t.Fatalf("等待失败: %v", err)
	}
	if !r.Ok || r.Message != "安装完成" {
		t.Fatalf("结果不对: %+v", r)
	}

	if _, err := waitResult(filepath.Join(t.TempDir(), "none.json"), 400*time.Millisecond); err == nil {
		t.Fatal("超时应报错")
	}
}
