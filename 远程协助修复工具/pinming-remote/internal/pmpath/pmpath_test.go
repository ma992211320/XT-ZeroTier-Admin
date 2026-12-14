package pmpath

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCandidateDirGlobs(t *testing.T) {
	globs := candidateDirGlobs([]string{`C:\`, `E:\`}, []string{`D:\自定义\RockTool`})
	if len(globs) != 1+2*len(relRockTool) {
		t.Fatalf("glob 数量 got %d", len(globs))
	}
	if globs[0] != `D:\自定义\RockTool` {
		t.Errorf("注册表目录应排最前，got %s", globs[0])
	}
	want := filepath.Join(`E:\`, "Program Files", "PinMing", "PMSS", "*", "Tools", "RockTool")
	found := false
	for _, g := range globs {
		if g == want {
			found = true
		}
	}
	if !found {
		t.Errorf("缺少 Program Files 层级候选: want %s in %v", want, globs)
	}
}

func TestIsPinmingNameAndIsBox(t *testing.T) {
	pinming := []string{"品茗盒子+", "PinMing PMSS", "品茗施工安全设施计算软件"}
	for _, n := range pinming {
		if !isPinmingName(n) {
			t.Errorf("%q 应认作品茗产品", n)
		}
	}
	for _, n := range []string{"ZeroTier One", "Microsoft Edge", ""} {
		if isPinmingName(n) {
			t.Errorf("%q 不该认作品茗产品", n)
		}
	}

	// 只有盒子本体带 Tools\RockTool，其它品茗产品装了也读不了锁
	box := []struct {
		name string
		want bool
	}{
		{"品茗盒子+", true},
		{"PinmingBox", true},
		{"HeZi V2.0.0", true},
		{"品茗施工安全设施计算软件", false},
	}
	for _, c := range box {
		if got := (Product{Name: c.name}).IsBox(); got != c.want {
			t.Errorf("Product{%q}.IsBox()=%v want %v", c.name, got, c.want)
		}
	}
}

// 建目录树：root/PinMing/PMSS/<box>/Tools/RockTool/error.log
func mkRockTool(t *testing.T, root, box string, mtime time.Time) string {
	t.Helper()
	dir := filepath.Join(root, "PinMing", "PMSS", box, "Tools", "RockTool")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "error.log")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewestFileAcrossCandidates(t *testing.T) {
	root := t.TempDir()
	_ = mkRockTool(t, root, "品茗盒子", time.Now().Add(-2*time.Hour))
	newest := mkRockTool(t, root, "品茗盒子+", time.Now())

	globs := []string{filepath.Join(root, "PinMing", "PMSS", "*", "Tools", "RockTool")}
	got := newestFile(globs, "error.log")
	if got != newest {
		t.Errorf("应取最新的一个: got %s want %s", got, newest)
	}
	if newestFile(globs, "不存在.log") != "" {
		t.Error("找不到时应返回空")
	}
}

func TestResolveHint(t *testing.T) {
	root := t.TempDir()
	logPath := mkRockTool(t, root, "盒子", time.Now())
	dir := filepath.Dir(logPath)
	exePath := filepath.Join(dir, "ReadLock.exe")
	os.WriteFile(exePath, []byte("mz"), 0o755)

	cases := []struct {
		hint, name, want string
	}{
		{logPath, "error.log", logPath},             // 直接给 log 文件
		{exePath, "error.log", logPath},             // 给 exe 找同目录 log
		{dir, "ReadLock.exe", exePath},              // 给目录
		{logPath, "ReadLock.exe", exePath},          // 给 log 找同目录 exe
		{filepath.Join(root, "无"), "error.log", ""}, // 路径不存在
		{"", "error.log", ""},                       // 空
	}
	for _, c := range cases {
		if got := resolveHint(c.hint, c.name); got != c.want {
			t.Errorf("resolveHint(%q,%q)=%q want %q", c.hint, c.name, got, c.want)
		}
	}
}

func TestFindWithHintPriority(t *testing.T) {
	root := t.TempDir()
	logPath := mkRockTool(t, root, "盒子", time.Now())

	// 非 Windows 下 logicalDrives/registry 都返回空，只有 hint 生效
	if got := FindRockToolLog(logPath); got != logPath {
		t.Errorf("hint 应直接命中: got %s", got)
	}
	if got := FindRockToolLog(""); got != "" {
		t.Errorf("无 hint 且无盘符候选应为空, got %s", got)
	}

	exePath := filepath.Join(filepath.Dir(logPath), "ReadLock.exe")
	os.WriteFile(exePath, []byte("mz"), 0o755)
	if got := FindReadLockExe("", logPath); got != exePath {
		t.Errorf("nearLog 同目录应命中: got %s", got)
	}
}

func mkLockTool(t *testing.T, root, box string, mtime time.Time) string {
	t.Helper()
	dir := filepath.Join(root, "PinMing", "PMSS", box, "Tools", "LockTool")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "error.log")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFindLockToolPreferred(t *testing.T) {
	root := t.TempDir()
	rockLog := mkRockTool(t, root, "盒子", time.Now())
	lockLog := mkLockTool(t, root, "盒子", time.Now())
	lockExe := filepath.Join(filepath.Dir(lockLog), "LockTool.exe")
	rockExe := filepath.Join(filepath.Dir(rockLog), "ReadLock.exe")
	if err := os.WriteFile(lockExe, []byte("mz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rockExe, []byte("mz"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := FindLockToolLog(lockLog); got != lockLog {
		t.Errorf("LockTool hint 应命中: got %s", got)
	}
	if got := FindLockToolLog(rockLog); got != "" && got != lockLog {
		// rock hint 不是 LockTool 目录；无盘符候选时全局搜索为空
		t.Errorf("RockTool hint 不应被认成 LockTool 日志: got %s", got)
	}
	if got := FindAuthLog(lockLog); got != lockLog {
		t.Errorf("FindAuthLog 优先 LockTool: got %s", got)
	}
	if got := FindReadLockExe("", rockLog); got != lockExe {
		t.Errorf("兄弟目录 LockTool.exe 应优先于 ReadLock.exe: got %s want %s", got, lockExe)
	}
	if got := FindReadLockExe(lockExe, ""); got != lockExe {
		t.Errorf("hint 指向 LockTool.exe 应直接命中: got %s", got)
	}
}
