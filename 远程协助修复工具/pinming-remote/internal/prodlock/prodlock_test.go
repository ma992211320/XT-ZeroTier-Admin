package prodlock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func exp() Expected { return Expected{Host: "192.168.42.41", Port: 7800} }

const wocaiINI = `[ComponentUrl]
LoadNetUrl=

[OnlineParamSet]
CheckNetLockWhenLocalLockEnabled=1
AutoSearch=0

[EncryptTypeSet]
ZjLock=1
Online=0
`

func writeProduct(t *testing.T, dir, exeName, ini string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, exeName)
	if err := os.WriteFile(exe, []byte("mz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ini != "" {
		if err := os.WriteFile(filepath.Join(dir, ConfigName), []byte(ini), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

func TestInspectWocaiNeedRepairKeepCheck(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", wocaiINI)
	r := Inspect(Options{ExePath: exe, Name: "新我材助手", Expected: exp(), SkipTCP: true})
	if r.Mode != ModeIndependent || r.Profile != ProfileWocai {
		t.Fatalf("mode/profile: %s %s", r.Mode, r.Profile)
	}
	if r.SoftwareID != 261 {
		t.Fatalf("softId %d", r.SoftwareID)
	}
	if r.ServerConfigured || r.NewNetLockEnabled || !r.NeedRepair || !r.CanRepair {
		t.Fatalf("应需修复: %+v", r)
	}
	if r.CheckMode != "1" {
		t.Fatalf("Check 应保持读取 1，got %s", r.CheckMode)
	}
}

func TestRepairOnlyTwoKeys(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", wocaiINI)
	msg, err := Repair(Options{ExePath: exe, Expected: exp(), SkipTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "备份") {
		t.Fatal(msg)
	}
	r := Inspect(Options{ExePath: exe, Expected: exp(), SkipTCP: true})
	if r.NeedRepair || r.Online != "1" || !r.ServerConfigured {
		t.Fatalf("修复后应正确: %+v", r)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ConfigName))
	s := string(raw)
	if !strings.Contains(s, "CheckNetLockWhenLocalLockEnabled=1") {
		t.Fatalf("Check 被改坏:\n%s", s)
	}
	if strings.Count(s, "Online=") != 1 {
		t.Fatalf("重复 Online:\n%s", s)
	}
	if !strings.Contains(s, "AutoSearch=0") || !strings.Contains(s, "ZjLock=1") {
		t.Fatalf("其它键丢失:\n%s", s)
	}
	baks, _ := filepath.Glob(filepath.Join(dir, "jencli.ini.*.bak"))
	if len(baks) < 1 {
		t.Fatal("应留下备份")
	}
}

func TestRefusePmConfig(t *testing.T) {
	if !isForbiddenConfig(`F:\WOCAI\Tools\PmConfig.ini`) {
		t.Fatal("Windows 风格 PmConfig 应拒绝")
	}
	if isForbiddenConfig(`F:\WOCAI\jencli.ini`) {
		t.Fatal("业务 jencli 不应拒绝")
	}

	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", "")
	tools := filepath.Join(dir, "Tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tools, "PmConfig.ini"), []byte("[ComponentUrl]\nLoadNetUrl=http://bimapi.pinming.cn:8001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := Inspect(Options{ExePath: exe, Expected: exp(), SkipTCP: true})
	if r.Mode != ModeSharedBox {
		t.Fatalf("只有 PmConfig 不应当成独立配置: %s %s", r.Mode, r.ConfigPath)
	}
	if _, err := Repair(Options{ExePath: exe, Expected: exp()}); err == nil {
		t.Fatal("无 jencli 不应修复")
	}
	raw, _ := os.ReadFile(filepath.Join(tools, "PmConfig.ini"))
	if !strings.Contains(string(raw), "bimapi.pinming.cn") {
		t.Fatal("PmConfig 被改动")
	}
}

func TestSharedBoxNoCreate(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "PMSS.exe", "")
	r := Inspect(Options{ExePath: exe, Name: "胜算", Expected: exp(), SkipTCP: true})
	if r.Mode != ModeSharedBox || r.NeedRepair {
		t.Fatalf("%+v", r)
	}
	if _, err := Repair(Options{ExePath: exe, Expected: exp()}); err == nil {
		t.Fatal("共用盒子不应新建 ini")
	}
	if fileExists(filepath.Join(dir, ConfigName)) {
		t.Fatal("不应创建 jencli.ini")
	}
}

func TestMissingIniWithTool(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", "")
	if err := os.WriteFile(filepath.Join(dir, ConfigToolName), []byte("tool"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := Inspect(Options{ExePath: exe, Expected: exp(), SkipTCP: true})
	if r.Mode != ModeIndependentMissingINI || r.CanRepair {
		t.Fatalf("%+v", r)
	}
	if !r.HasConfigTool {
		t.Fatal("应看到配置程序")
	}
}

func TestRockeyAuthMatch(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", wocaiINI)
	if err := os.WriteFile(filepath.Join(dir, RockeyName), []byte("RockeyInfo=\nSoftId=261\nRunMode=1\nAreaId=100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	total := 10
	r := Inspect(Options{
		ExePath:  exe,
		Expected: exp(),
		SkipTCP:  true,
		Auth: AuthContext{Known: true, Items: []AuthItem{{
			SoftID: "261", SoftName: "我材助手", Total: &total, Expire: "2028-05-27",
		}}},
	})
	if r.SoftwareID != 261 || r.Authorized == nil || !*r.Authorized {
		t.Fatalf("授权应对上: %+v", r)
	}
	if !strings.Contains(r.AuthText, "10节点") || !strings.Contains(r.AuthText, "2028-05-27") {
		t.Fatalf("AuthText %s", r.AuthText)
	}
	if r.AreaID != "100" {
		t.Fatalf("AreaId %s", r.AreaID)
	}
}

func TestAuthUnknownNotNoLicense(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", wocaiINI)
	r := Inspect(Options{ExePath: exe, Expected: exp(), SkipTCP: true})
	if r.Authorized != nil {
		t.Fatal("未读锁时 Authorized 应为 nil")
	}
	if !strings.Contains(r.AuthText, "尚未检测") {
		t.Fatalf("应提示先读锁: %s", r.AuthText)
	}
}

func TestLearningIgnoresHistory(t *testing.T) {
	dir := t.TempDir()
	exe := writeProduct(t, dir, "Wocai.exe", wocaiINI)
	logp := filepath.Join(dir, "error.log")
	old := "2026-08-01 10:00:00 学习版\n"
	if err := os.WriteFile(logp, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(logp, past, past)

	r := Inspect(Options{ExePath: exe, Expected: exp(), SkipTCP: true})
	if r.LearningVersionDetected {
		t.Fatal("未启动过不应扫历史学习版")
	}

	after := time.Now()
	r2 := Inspect(Options{
		ExePath: exe, Expected: exp(), SkipTCP: true,
		LaunchAfter: after, LogSizeBefore: int64(len(old)),
	})
	if r2.LearningVersionDetected {
		t.Fatal("启动后无新日志不应判学习版")
	}

	f, err := os.OpenFile(logp, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(time.Now().Format("2006-01-02 15:04:05") + " 学习版\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	r3 := Inspect(Options{
		ExePath: exe, Expected: exp(), SkipTCP: true,
		LaunchAfter: after, LogSizeBefore: int64(len(old)),
	})
	if !r3.LearningVersionDetected {
		t.Fatal("本次新增学习版应检出")
	}
}

func TestRepairRefusesWhenRunning(t *testing.T) {
	old := processRunningFn
	processRunningFn = func(string) bool { return true }
	t.Cleanup(func() { processRunningFn = old })
	exe := writeProduct(t, t.TempDir(), "Wocai.exe", wocaiINI)
	if _, err := Repair(Options{ExePath: exe, Expected: exp()}); err == nil {
		t.Fatal("运行中应拒绝")
	}
}

func TestPlaceToolKeepsNameAndDir(t *testing.T) {
	srcDir := t.TempDir()
	prod := t.TempDir()
	src := filepath.Join(srcDir, ConfigToolName)
	if err := os.WriteFile(src, []byte("official"), 0o755); err != nil {
		t.Fatal(err)
	}
	dest, err := PlaceConfigTool(prod, src)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dest) != ConfigToolName {
		t.Fatalf("不能改名: %s", dest)
	}
	if !sameDir(dest, filepath.Join(prod, "x")) && !strings.EqualFold(filepath.Dir(dest), prod) {
		t.Fatalf("应在产品目录: %s", dest)
	}
	if _, err := LaunchableConfigTool(prod, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := LaunchableConfigTool(prod, src); err == nil {
		t.Fatal("禁止从缓存目录启动")
	}
	if !MustNotLaunchFrom(src, srcDir) {
		t.Fatal("缓存目录应标记禁止启动")
	}
}

func TestDefaultIndependentProfile(t *testing.T) {
	exe := writeProduct(t, t.TempDir(), "PMJS.exe", wocaiINI)
	r := Inspect(Options{ExePath: exe, Name: "计价", Expected: exp(), SkipTCP: true})
	if r.Profile != ProfileDefault || r.Mode != ModeIndependent {
		t.Fatalf("%s %s", r.Profile, r.Mode)
	}
	if _, err := Repair(Options{ExePath: exe, Expected: exp()}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), ConfigName))
	if !strings.Contains(string(raw), "CheckNetLockWhenLocalLockEnabled=1") {
		t.Fatal("默认独立 profile 也不得改 Check")
	}
}

func TestPreviewMentionsKeepCheck(t *testing.T) {
	exe := writeProduct(t, t.TempDir(), "Wocai.exe", wocaiINI)
	s := Preview(Options{ExePath: exe, Name: "我材助手", Expected: exp()})
	if !strings.Contains(s, "LoadNetUrl=(空)") || !strings.Contains(s, "Online=0") {
		t.Fatal(s)
	}
	if !strings.Contains(s, "CheckNetLockWhenLocalLockEnabled") {
		t.Fatal(s)
	}
}
