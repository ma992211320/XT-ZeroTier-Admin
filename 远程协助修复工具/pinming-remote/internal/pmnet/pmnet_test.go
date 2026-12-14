package pmnet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeBox(t *testing.T, root, box string, ini string) string {
	t.Helper()
	dir := filepath.Join(root, "PinMing", "PMSS", box)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "PmNet.exe")
	if err := os.WriteFile(exe, []byte("mz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ini != "" {
		if err := os.WriteFile(filepath.Join(dir, "jencli.ini"), []byte(ini), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

func exp() Expected { return Expected{Host: "192.168.42.41", Port: 7800} }

const goodINI = `[ComponentUrl]
LoadNetUrl=http://192.168.42.41:7800

[OnlineParamSet]
CheckNetLockWhenLocalLockEnabled=2
AutoSearch=0

[EncryptTypeSet]
ZjLock=1
Online=1
`

func TestInspectAllCorrect(t *testing.T) {
	root := t.TempDir()
	exe := writeBox(t, root, "品茗盒子+", goodINI)
	r := Inspect(exe, exp(), 200*time.Millisecond)
	if r.ExePath != exe {
		t.Fatalf("exe got %s", r.ExePath)
	}
	if r.NeedRepair {
		t.Fatalf("不应需要修复: %+v", r.Items)
	}
	if r.Level == "bad" {
		t.Fatalf("配置正确不应 bad: %s", r.Summary)
	}
}

func TestInspectWrongIPAndPortAndBrokenURL(t *testing.T) {
	root := t.TempDir()
	exe := writeBox(t, root, "品茗盒子+", "[ComponentUrl]\nLoadNetUrl=http://192.168.1.1:7900\n[EncryptTypeSet]\nOnline=1\n")
	r := Inspect(exe, exp(), 50*time.Millisecond)
	if !r.NeedRepair || r.Host != "192.168.1.1" || r.Port != 7900 {
		t.Fatalf("应识别错误地址: host=%s port=%d need=%v", r.Host, r.Port, r.NeedRepair)
	}

	exe2 := writeBox(t, t.TempDir(), "盒子", "[ComponentUrl]\nLoadNetUrl=not-a-url\n[EncryptTypeSet]\nOnline=1\n")
	r2 := Inspect(exe2, exp(), 50*time.Millisecond)
	if !r2.NeedRepair {
		t.Fatal("损坏 URL 应需要修复")
	}
}

func TestInspectOnlineZeroAndMissingKey(t *testing.T) {
	root := t.TempDir()
	exe := writeBox(t, root, "品茗盒子+", "[EncryptTypeSet]\nZjLock=1\nOnline=0\n[ComponentUrl]\nLoadNetUrl=http://192.168.42.41:7800\n")
	r := Inspect(exe, exp(), 50*time.Millisecond)
	if r.Online != "0" || !r.NeedRepair {
		t.Fatalf("Online=0 应需修复: %+v", r)
	}

	exe2 := writeBox(t, t.TempDir(), "盒子2", "[EncryptTypeSet]\nZjLock=1\n[ComponentUrl]\nLoadNetUrl=http://192.168.42.41:7800\n")
	r2 := Inspect(exe2, exp(), 50*time.Millisecond)
	if r2.Online != "" || !r2.NeedRepair {
		t.Fatal("缺 Online 键应需修复")
	}
}

func TestInspectMissingIni(t *testing.T) {
	exe := writeBox(t, t.TempDir(), "品茗盒子+", "")
	r := Inspect(exe, exp(), 50*time.Millisecond)
	if r.Level != "bad" || !strings.Contains(r.Summary, "jencli.ini") {
		t.Fatalf("缺配置应 bad: %s", r.Summary)
	}
}

func TestIgnoreAuxJencli(t *testing.T) {
	root := t.TempDir()
	aux := filepath.Join(root, "PinMing", "PMSS", "品茗盒子+", "Tools", "RockTool")
	os.MkdirAll(aux, 0o755)
	os.WriteFile(filepath.Join(aux, "PmNet.exe"), []byte("x"), 0o755)
	os.WriteFile(filepath.Join(aux, "jencli.ini"), []byte("[NET_CONFIG]\nHOSTADDR=x\nTCPPORT=7900\n"), 0o644)
	if !isAuxTool(filepath.Join(aux, "PmNet.exe")) {
		t.Fatal("RockTool 下的 PmNet 应忽略")
	}
	r := Inspect(filepath.Join(aux, "jencli.ini"), exp(), 50*time.Millisecond)
	if r.ExePath != "" && isAuxTool(r.ExePath) {
		t.Fatal("不应选中辅助工具目录")
	}
}

func TestPickNewestAmongMany(t *testing.T) {
	old := writeBox(t, t.TempDir(), "旧", goodINI)
	time.Sleep(10 * time.Millisecond)
	neu := writeBox(t, t.TempDir(), "新", goodINI)
	got := pick([]string{old, neu})
	if got != neu {
		t.Fatalf("应选更新的: got %s want %s", got, neu)
	}
}

func TestRepairThenReread(t *testing.T) {
	exe := writeBox(t, t.TempDir(), "品茗盒子+", "[ComponentUrl]\nLoadNetUrl=http://10.0.0.1:1234\n[EncryptTypeSet]\nOnline=0\nZjLock=0\n")
	msg, err := Repair(exe, exp())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "备份") {
		t.Fatal(msg)
	}
	r := Inspect(exe, exp(), 50*time.Millisecond)
	if r.NeedRepair || r.Online != "1" || r.Host != "192.168.42.41" || r.Port != 7800 {
		t.Fatalf("修复后应正确: %+v", r)
	}
	// 重复修复不报错、不复制键
	if _, err := Repair(exe, exp()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "jencli.ini"))
	if strings.Count(string(raw), "Online=") != 1 {
		t.Fatalf("重复修复产生了重复键:\n%s", raw)
	}
	baks, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "jencli.ini.*.bak"))
	if len(baks) < 1 {
		t.Fatal("应留下备份")
	}
}

func TestRepairReadonlyKeepsOriginal(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受目录写权限限制")
	}
	root := t.TempDir()
	exe := writeBox(t, root, "盒子", "[EncryptTypeSet]\nOnline=0\n")
	ini := filepath.Join(filepath.Dir(exe), "jencli.ini")
	orig, _ := os.ReadFile(ini)
	dir := filepath.Dir(ini)
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0755) })
	_, err := Repair(exe, exp())
	if err == nil {
		t.Fatal("无写权限应失败")
	}
	os.Chmod(dir, 0755)
	got, _ := os.ReadFile(ini)
	if string(got) != string(orig) {
		t.Fatal("失败时原配置不应损坏")
	}
}

func TestConfigOKTCPDownIsWarnNotRepairFail(t *testing.T) {
	exe := writeBox(t, t.TempDir(), "品茗盒子+", goodINI)
	r := Inspect(exe, exp(), 50*time.Millisecond)
	if r.NeedRepair {
		t.Fatal("配置已是目标值")
	}
	if r.TCPOK && r.Level != "ok" {
		t.Fatal(r.Summary)
	}
	if !r.TCPOK && r.Level != "warn" {
		t.Fatalf("端口不通应为 warn: %s", r.Level)
	}
}

func TestParseServer(t *testing.T) {
	h, p := parseServer("http://192.168.42.41:7800")
	if h != "192.168.42.41" || p != 7800 {
		t.Fatalf("%s %d", h, p)
	}
	h, p = parseServer("http://[::1]:7800")
	if h != "::1" || p != 7800 {
		t.Fatalf("ipv6 %s %d", h, p)
	}
}
