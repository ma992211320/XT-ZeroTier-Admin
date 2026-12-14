package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestApplyPortableAtReplacesAndRollback(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	next := filepath.Join(dir, "app-1.1.0.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(next, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := applyPortableAt(exe, next); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "new" {
		t.Fatalf("替换后内容应为 new，实际 %q", got)
	}
	old, err := os.ReadFile(exe + ".old")
	if err != nil {
		t.Fatalf("应留下 .old: %v", err)
	}
	if string(old) != "old" {
		t.Fatalf(".old 应为原内容，实际 %q", old)
	}
	if _, err := os.Stat(next); !os.IsNotExist(err) {
		t.Fatal("新包应已被挪走，不应残留版本文件名")
	}

	if err := RollbackPortable(exe); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	got, _ = os.ReadFile(exe)
	if string(got) != "old" {
		t.Fatalf("回滚后应为 old，实际 %q", got)
	}
}

func TestApplyPortableAtRejectsSameName(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := applyPortableAt(exe, exe); err == nil {
		t.Fatal("文件名冲突必须拒绝")
	}
}

func TestDetectEditionDefaultsPortable(t *testing.T) {
	if got := DetectEdition(); got != EditionPortable {
		t.Fatalf("测试进程旁没有 unins000.exe，应为 portable，实际 %s", got)
	}
}

func TestQuotePSEscapesQuotes(t *testing.T) {
	if got := quotePS(`a'b`); got != `'a''b'` {
		t.Fatalf("quotePS = %q", got)
	}
}

func TestPortableRestartCmdAtWaitsForPID(t *testing.T) {
	got := portableRestartCmdAt(`C:\USERS\HELLO~1\APP.EXE`, `C:\USERS\HELLO~1`, 4242)
	if !strings.Contains(got, "set PID=4242") {
		t.Fatalf("应等待旧 PID，实际 %s", got)
	}
	if !strings.Contains(got, `tasklist /FI "PID eq %PID%"`) {
		t.Fatalf("应用 tasklist 探测旧进程，实际 %s", got)
	}
	if !strings.Contains(got, `start "" /D "%DIR%" "%EXE%"`) {
		t.Fatalf("应用 start 拉起，实际 %s", got)
	}
	if !isRestartASCII(got) {
		t.Fatal("cmd 脚本必须是 ASCII，避免中文代码页")
	}
}

func TestPortableRestartPSAtWaitsForPID(t *testing.T) {
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "XT项目管理")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(exeDir, "app.exe")
	got := portableRestartPSAt(exe, 4242)
	if !strings.Contains(got, "$p=4242") {
		t.Fatalf("应等待旧 PID，实际 %s", got)
	}
	if !strings.Contains(got, "Get-Process -Id $p") {
		t.Fatalf("应按 PID 探测旧进程，实际 %s", got)
	}
	if !strings.Contains(got, "Start-Sleep -Milliseconds 200") || !strings.Contains(got, "-lt 100") {
		t.Fatalf("应最多等约 20 秒，实际 %s", got)
	}
	if !strings.Contains(got, "Start-Sleep -Milliseconds 800") {
		t.Fatalf("PID 退出后应再留一会放锁，实际 %s", got)
	}
	if !strings.Contains(got, "Start-Process -FilePath $exe") {
		t.Fatalf("应用 Start-Process 拉起，实际 %s", got)
	}
	if !strings.Contains(got, quotePS(exe)) {
		t.Fatalf("exe 路径应进单引号，实际 %s", got)
	}
	enc, err := portableRestartEncoded(exe, 4242)
	if err != nil || enc == "" {
		t.Fatalf("EncodedCommand 不应为空: %v", err)
	}
	if enc == got {
		t.Fatal("EncodedCommand 应是 Base64，不能是明文脚本")
	}
}

func TestParseWaitPID(t *testing.T) {
	if got := ParseWaitPID([]string{"app.exe"}); got != 0 {
		t.Fatalf("无参数应为 0，实际 %d", got)
	}
	if got := ParseWaitPID([]string{"app.exe", "--wait-pid", "4242"}); got != 4242 {
		t.Fatalf("空格形式应为 4242，实际 %d", got)
	}
	if got := ParseWaitPID([]string{"app.exe", "--wait-pid=77"}); got != 77 {
		t.Fatalf("等号形式应为 77，实际 %d", got)
	}
	if got := ParseWaitPID([]string{"app.exe", "--wait-pid", "-1"}); got != 0 {
		t.Fatalf("非法 PID 应为 0，实际 %d", got)
	}
	if got := ParseWaitPID([]string{"app.exe", "--wait-pid"}); got != 0 {
		t.Fatalf("缺值应为 0，实际 %d", got)
	}
}

func TestWaitPIDArgs(t *testing.T) {
	got := WaitPIDArgs(9)
	if len(got) != 2 || got[0] != "--wait-pid" || got[1] != "9" {
		t.Fatalf("WaitPIDArgs = %v", got)
	}
	if WaitPIDArgs(0) != nil {
		t.Fatal("pid<=0 不应带参数")
	}
}

func TestCleanupOldExeAtRemovesSibling(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "XT项目管理-用户端-1.0.36.exe")
	old := exe + ".old"
	if err := os.WriteFile(old, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ReopenMarkPath(exe), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "品茗项目管理-储存端-1.0.11.exe.old")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanupOldExeAt(exe)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("应删掉自身 .old")
	}
	if HasReopenMark(exe) {
		t.Fatal("应删掉 .reopen")
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("应删掉同目录旧名 .old")
	}
}

func TestReopenMarkAndRecentOld(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	if ShouldReopenUI(exe) {
		t.Fatal("无标记无 .old 不应 reopen")
	}
	if err := WriteReopenMark(exe); err != nil {
		t.Fatal(err)
	}
	if !HasReopenMark(exe) || !ShouldReopenUI(exe) {
		t.Fatal("有标记应 reopen")
	}
	ClearReopenMark(exe)
	if ShouldReopenUI(exe) {
		t.Fatal("清标记后不应 reopen")
	}
	old := filepath.Join(dir, "app.exe.old")
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasRecentOldExe(dir, time.Minute) {
		t.Fatal("刚写下的 .old 应算近期")
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if HasRecentOldExe(dir, 30*time.Minute) {
		t.Fatal("两小时前的 .old 不应算近期")
	}
}
