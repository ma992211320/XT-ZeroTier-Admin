package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPortable(t *testing.T) {
	inst := `C:\Program Files\XT项目管理\用户端\PinmingProjectsClient.exe`
	dir := `C:\Program Files\XT项目管理\用户端`
	green := `D:\软件\XT项目管理-用户端-1.0.69.exe`
	if !isPortableOf(green, "PinmingProjectsClient.exe", "PinmingProjectsClient.exe", inst, dir) {
		t.Fatal("文件名带版本号的绿色版按原始文件名认出来")
	}
	if !isPortableOf(`D:\tools\pinmingprojectsclient.exe`, "", "PinmingProjectsClient.exe", inst, dir) {
		t.Fatal("同名 exe 不分大小写")
	}
	if isPortableOf(`c:/program files/XT项目管理/用户端/PinmingProjectsClient.exe`, "PinmingProjectsClient.exe", "PinmingProjectsClient.exe", inst, dir) {
		t.Fatal("安装版本身不算")
	}
	if isPortableOf(`C:\Program Files\XT项目管理\用户端\old\PinmingProjectsClient.exe`, "", "PinmingProjectsClient.exe", inst, dir) {
		t.Fatal("安装目录里的不算")
	}
	if isPortableOf(`D:\x\Other.exe`, "Other.exe", "PinmingProjectsClient.exe", inst, dir) {
		t.Fatal("别的软件不算")
	}
	if got := runCommand(inst, `"`+green+`" -tray`); got != `"`+inst+`" -tray` {
		t.Fatal("保留参数", got)
	}
	if got := runCommand(inst, `"`+green+`"`); got != `"`+inst+`"` {
		t.Fatal("无参数", got)
	}
}

func TestFindDup(t *testing.T) {
	sep := catalogApp{BetaRegKey: "PinmingRemoteAssistBeta"}
	if findDup(catalogApp{}, installed{Found: true}, installed{Found: true}) != nil {
		t.Fatal("共用一个安装项的软件不会有两份")
	}
	if findDup(sep, installed{Found: true, Version: "3.2.9"}, installed{}) != nil {
		t.Fatal("只装一份不提示")
	}
	d := findDup(sep, installed{Found: true, Version: "3.2.9"}, installed{Found: true, Version: "CS3.2.8"})
	if d == nil || d.OldChannel != "beta" || d.NewChannel != "stable" || d.Sig != "3.2.9|CS3.2.8" {
		t.Fatal("正式版更新，删测试版", d)
	}
	if d := findDup(sep, installed{Found: true, Version: "3.2.8"}, installed{Found: true, Version: "CS3.2.8"}); d == nil || d.OldChannel != "beta" {
		t.Fatal("版本一样留正式版", d)
	}
	if d := findDup(sep, installed{Found: true, Version: "2.6.5"}, installed{Found: true, Version: "CS3.2.8"}); d == nil || d.OldChannel != "stable" || d.OldVersion != "2.6.5" {
		t.Fatal("测试版更新，删正式版", d)
	}
}

func TestPickChannel(t *testing.T) {
	both := catalogApp{Stable: &pkgInfo{Version: "1.0.69"}, Beta: &pkgInfo{Version: "CS1.0.5"}}
	none := installed{}
	if ch := pickChannel(both, "", none, none); ch != "stable" {
		t.Fatal("默认正式版", ch)
	}
	if ch := pickChannel(both, "", installed{Found: true, Version: "CS1.0.5"}, none); ch != "beta" {
		t.Fatal("装的是测试版就显示测试版", ch)
	}
	if ch := pickChannel(both, "stable", installed{Found: true, Version: "CS1.0.5"}, none); ch != "stable" {
		t.Fatal("用户选过的优先", ch)
	}
	if ch := pickChannel(catalogApp{Beta: &pkgInfo{Version: "CS1.0.5"}}, "stable", none, none); ch != "beta" {
		t.Fatal("只有测试版包就用测试版", ch)
	}
	sep := catalogApp{BetaRegKey: "PinmingRemoteAssistBeta", Stable: &pkgInfo{Version: "3.2.9"}, Beta: &pkgInfo{Version: "CS3.2.8"}}
	if ch := pickChannel(sep, "", none, installed{Found: true}); ch != "beta" {
		t.Fatal("独立测试版只装了测试版", ch)
	}
	if ch := pickChannel(sep, "", installed{Found: true}, installed{Found: true}); ch != "stable" {
		t.Fatal("两份都装默认正式版", ch)
	}
}

func TestBuildViewActions(t *testing.T) {
	app := catalogApp{Key: "client", Stable: &pkgInfo{Version: "1.0.69", Size: 3 << 20}, Beta: &pkgInfo{Version: "CS1.0.5"}}
	cases := []struct {
		name, channel, blocked string
		inst                   installed
		want                   string
	}{
		{"没装", "stable", "", installed{}, "install"},
		{"旧版", "stable", "", installed{Found: true, Version: "1.0.68"}, "update"},
		{"最新", "stable", "", installed{Found: true, Version: "1.0.69"}, "none"},
		{"比清单还新", "stable", "", installed{Found: true, Version: "1.0.70"}, "none"},
		{"装正式版选测试版", "beta", "", installed{Found: true, Version: "1.0.69"}, "switch"},
		{"装测试版选正式版", "stable", "", installed{Found: true, Version: "CS1.0.5"}, "switch"},
		{"测试版更新", "beta", "", installed{Found: true, Version: "CS1.0.4"}, "update"},
		{"没登录", "stable", "login", installed{}, "login"},
		{"没购买要更新", "stable", "purchase", installed{Found: true, Version: "1.0.1"}, "buy"},
		{"没购买但已是最新", "stable", "purchase", installed{Found: true, Version: "1.0.69"}, "none"},
	}
	for _, c := range cases {
		a := app
		a.Blocked = c.blocked
		if v := buildView(a, c.channel, c.inst); v.Action != c.want {
			t.Errorf("%s：得到 %s，应为 %s", c.name, v.Action, c.want)
		}
	}
	if v := buildView(catalogApp{}, "stable", installed{}); v.Action != "none" || v.Latest != "" {
		t.Error("没有安装包不应有按钮")
	}
	sep := catalogApp{BetaRegKey: "X", Stable: &pkgInfo{Version: "3.2.9"}, Beta: &pkgInfo{Version: "CS3.2.8"}}
	if v := buildView(sep, "beta", installed{Found: true, Version: "CS3.2.8"}); v.Action != "none" {
		t.Error("独立测试版不算切换", v.Action)
	}
}

func TestResolveExe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "a.exe")
	_ = os.WriteFile(exe, []byte("x"), 0o644)
	if got := resolveExe("a.exe", installed{Location: dir}); got != exe {
		t.Fatal("安装目录", got)
	}
	if got := resolveExe("a.exe", installed{Icon: `"` + exe + `",0`}); got != exe {
		t.Fatal("图标目录", got)
	}
	t.Setenv("BOXTEST_DIR", dir)
	if got := resolveExe("%BOXTEST_DIR%/a.exe", installed{}); got != exe {
		t.Fatal("环境变量", got)
	}
	if got := resolveExe("b.exe", installed{Location: dir}); got != "" {
		t.Fatal("文件不在应为空", got)
	}
	if expandEnv("%NOPE_X%\\a") != "%NOPE_X%\\a" || expandEnv("100%") != "100%" {
		t.Fatal("不认识的变量应原样保留")
	}
}

func TestUninstallCommand(t *testing.T) {
	cases := [][4]string{
		{`"C:\Program Files\XTLockHelper\unins000.exe"`, "/VERYSILENT", `C:\Program Files\XTLockHelper\unins000.exe`, `"C:\Program Files\XTLockHelper\unins000.exe" /VERYSILENT`},
		{`MsiExec.exe /I{ABC-1}`, "/qn", `MsiExec.exe`, `"MsiExec.exe" /X{ABC-1} /qn`},
		{`MsiExec.exe /X{ABC-1}`, "", `MsiExec.exe`, `"MsiExec.exe" /X{ABC-1}`},
		{`C:\Program Files\Beta\unins000.exe /uninstall`, "/verysilent", `C:\Program Files\Beta\unins000.exe`, `"C:\Program Files\Beta\unins000.exe" /uninstall /verysilent`},
	}
	for _, c := range cases {
		exe, line := uninstallCommand(c[0], c[1])
		if exe != c[2] || line != c[3] {
			t.Errorf("%s → %q %q", c[0], exe, line)
		}
	}
}

// 历史版本：列出所选渠道的旧版、标出本机装的那一版，按版本号找得到，没下载权限时不能装。
func TestHistoryVersions(t *testing.T) {
	c := catalogApp{Key: "client", Name: "用户端", Stable: &pkgInfo{Version: "1.0.71", URL: "/x", SHA256: "a",
		History: []pkgInfo{{Version: "1.0.70", Size: 8 << 20, URL: "/x&version=1.0.70", SHA256: "b"}, {Version: "1.0.69"}}}}
	v := buildView(c, "stable", installed{Found: true, Version: "1.0.70"})
	if len(v.History) != 2 || !v.History[0].Current || v.History[1].Current || !v.History[0].CanGet || v.History[1].CanGet {
		t.Fatalf("历史版本视图不对：%+v", v.History)
	}
	if p := c.pkgVersion("stable", "1.0.69"); p == nil || p.Version != "1.0.69" {
		t.Fatal("按版本号应能找到")
	}
	if c.pkgVersion("stable", "1.0.50") != nil || c.pkgVersion("beta", "1.0.70") != nil {
		t.Fatal("没有的版本、没有的渠道应返回 nil")
	}
}
