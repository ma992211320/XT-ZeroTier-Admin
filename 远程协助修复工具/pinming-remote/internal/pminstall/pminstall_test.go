package pminstall

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeInfo struct {
	name  string
	isDir bool
	mod   time.Time
}

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return 1 }
func (f fakeInfo) Mode() os.FileMode  { return 0o644 }
func (f fakeInfo) ModTime() time.Time { return f.mod }
func (f fakeInfo) IsDir() bool        { return f.isDir }
func (f fakeInfo) Sys() any           { return nil }

func isolatedEnv() *Env {
	e := &Env{}
	e.initDefaults()
	e.Drives = func() []string { return nil }
	e.Uninstall = func() []UninstallEntry { return nil }
	e.RunningImages = func() []string { return nil }
	e.ShortcutDirs = func() []string { return nil }
	e.FileVersion = func(string) string { return "" }
	e.Now = time.Date(2026, 8, 29, 12, 0, 0, 0, time.Local)
	return e
}

func writeBox(t *testing.T, root string, cache any, mod time.Time) string {
	t.Helper()
	dir := filepath.Join(root, "PinMing", "PMSS", "品茗盒子+", "datas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(filepath.Dir(dir), "PMBox.exe")
	if err := os.WriteFile(exe, []byte("box"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(cache)
	if err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(dir, "soft_dic.cache")
	if err := os.WriteFile(cp, append([]byte{0xEF, 0xBB, 0xBF}, b...), 0o644); err != nil {
		t.Fatal(err)
	}
	if !mod.IsZero() {
		if err := os.Chtimes(cp, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

func soft(name, loc, exe string, typ int, ver string) PMBoxSoftware {
	return PMBoxSoftware{
		IsMainVersion:   true,
		DisplayName:     name,
		InstallLocation: loc,
		ExeName:         exe,
		SoftType:        typ,
		Version:         ver,
		Area:            "浙江",
	}
}

func TestCacheInstalledAndStale(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "品茗软件", "胜算")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(appDir, "PMSS.exe")
	if err := os.WriteFile(exe, []byte("pmss"), 0o755); err != nil {
		t.Fatal(err)
	}
	missingDir := filepath.Join(root, "不存在的目录")
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{
		soft("胜算", appDir, "PMSS.exe", 1, "7.0.4.3685"),
		soft("数据助手", missingDir, "PMSJZS.exe", 2, "1.0.0.9999"),
	}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.FileVersion = func(p string) string {
		if strings.EqualFold(filepath.Base(p), "PMSS.exe") {
			return "7.0.4.3685"
		}
		return ""
	}
	r := e.run(context.Background())
	if !r.Box.Installed || !r.CacheReadable {
		t.Fatalf("盒子/缓存: installed=%v readable=%v err=%s", r.Box.Installed, r.CacheReadable, r.Box.CacheError)
	}
	if r.InstalledCount != 1 || r.StaleCount != 1 {
		t.Fatalf("计数 installed=%d stale=%d products=%d", r.InstalledCount, r.StaleCount, len(r.Products))
	}
	var gotInst, gotStale bool
	for _, p := range r.Products {
		if p.Status == InstallVerified && p.Name == "胜算" && p.EffectiveVersion == "7.0.4.3685" && p.PMBoxVisibility == PMBoxVisible {
			gotInst = true
		}
		if p.Status == InstallStale && p.Name == "数据助手" && strings.Contains(p.Warning, "主程序不存在") {
			gotStale = true
		}
	}
	if !gotInst || !gotStale {
		t.Fatalf("状态不对: %+v", r.Products)
	}
}

func TestDriveOffline(t *testing.T) {
	root := t.TempDir()
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{
		soft("胜算", `F:\PinMing\ShengSuan`, "PMSS.exe", 1, "7.0.4.3685"),
	}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.VolumeOK = func(p string) bool {
		if volumeName(p) == "F:" {
			return false
		}
		return defaultVolumeOK(p)
	}
	r := e.run(context.Background())
	if r.DriveOfflineCount != 1 || r.InstalledCount != 0 {
		t.Fatalf("离线计数 got offline=%d installed=%d", r.DriveOfflineCount, r.InstalledCount)
	}
	if r.Products[0].Status != InstallDriveOffline {
		t.Fatalf("status=%s", r.Products[0].Status)
	}
}

func TestDedupAndSameExeTwoSoftTypes(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "App")
	os.MkdirAll(appDir, 0o755)
	exe := filepath.Join(appDir, "PMSS.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	item := soft("胜算", appDir, "PMSS.exe", 1, "1.0")
	dup := item
	other := soft("胜算江苏", appDir, "PMSS.exe", 52, "1.0")
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{item, dup, other}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	r := e.run(context.Background())
	if r.ProductCount != 2 {
		t.Fatalf("产品数=%d want 2", r.ProductCount)
	}
	if r.InstanceCount != 1 {
		t.Fatalf("实例数=%d want 1", r.InstanceCount)
	}
}

func TestRegistryDiscoveredNotVisible(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "PinMing", "Other")
	os.MkdirAll(appDir, 0o755)
	exe := filepath.Join(appDir, "Wocai.exe")
	os.WriteFile(exe, []byte("wc"), 0o755)
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: nil}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.Uninstall = func() []UninstallEntry {
		return []UninstallEntry{{
			Name: "品茗我材助手", Version: "3.0.3.153", Publisher: "品茗",
			Location: appDir, DisplayIcon: exe,
		}}
	}
	r := e.run(context.Background())
	if r.DiscoveredCount != 1 {
		t.Fatalf("discovered=%d products=%+v", r.DiscoveredCount, r.Products)
	}
	p := r.Products[0]
	if p.Status != InstallDiscovered || p.PMBoxVisibility != PMBoxNotVisible {
		t.Fatalf("got status=%s vis=%s", p.Status, p.PMBoxVisibility)
	}
	if p.DiscoverySource != "卸载注册表" {
		t.Fatalf("source=%s", p.DiscoverySource)
	}
}

func TestProcessDiscovery(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "Run")
	os.MkdirAll(appDir, 0o755)
	exe := filepath.Join(appDir, "MZCloud.exe")
	os.WriteFile(exe, []byte("mz"), 0o755)
	box := writeBox(t, root, PMBoxSoftDictionary{}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.RunningImages = func() []string { return []string{exe} }
	r := e.run(context.Background())
	if r.DiscoveredCount != 1 {
		t.Fatalf("discovered=%d", r.DiscoveredCount)
	}
	if r.Products[0].DiscoverySource != "运行中进程" {
		t.Fatalf("source=%s", r.Products[0].DiscoverySource)
	}
}

func TestBrokenShortcutNoHistory(t *testing.T) {
	root := t.TempDir()
	desk := filepath.Join(root, "Desktop")
	os.MkdirAll(desk, 0o755)
	lnk := filepath.Join(desk, "胜算.lnk")
	os.WriteFile(lnk, []byte("x"), 0o644)
	box := writeBox(t, root, PMBoxSoftDictionary{}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.ShortcutDirs = func() []string { return []string{desk} }
	e.ShortcutTarget = func(string) (string, error) {
		return `F:\Gone\PMSS.exe`, nil
	}
	r := e.run(context.Background())
	if len(r.Products) != 0 {
		t.Fatalf("失效快捷方式不应造历史: %+v", r.Products)
	}
}

func TestChinesePath(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "品茗软件", "茗算BIM土建计量软件2025")
	os.MkdirAll(appDir, 0o755)
	exe := filepath.Join(appDir, "PMSS.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{
		soft("茗算BIM土建计量软件2025", appDir, "PMSS.exe", 10, "1.0.8.49190"),
	}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	r := e.run(context.Background())
	if r.InstalledCount != 1 || !strings.Contains(r.Products[0].ExePath, "茗算BIM土建计量软件2025") {
		t.Fatalf("中文路径失败: %+v", r.Products)
	}
}

func TestCacheOlderThan7Days(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "A")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, "PMSS.exe"), []byte("x"), 0o755)
	old := time.Date(2026, 5, 25, 17, 38, 0, 0, time.Local)
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{
		soft("胜算", appDir, "PMSS.exe", 1, "1"),
	}}, old)
	e := isolatedEnv()
	e.Hint = box
	r := e.run(context.Background())
	if r.CacheFreshness != "stale" {
		t.Fatalf("freshness=%s", r.CacheFreshness)
	}
	if !strings.Contains(r.CacheWarning, "较旧") {
		t.Fatalf("warning=%s", r.CacheWarning)
	}
}

func TestHasUpdateFalseButCacheExpired(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "A")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, "PMSS.exe"), []byte("x"), 0o755)
	item := soft("胜算", appDir, "PMSS.exe", 1, "1")
	item.HasUpdate = false
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{item}}, old)
	e := isolatedEnv()
	e.Hint = box
	r := e.run(context.Background())
	if len(r.Products) == 0 {
		t.Fatalf("应有产品: readable=%v err=%s", r.CacheReadable, r.Box.CacheError)
	}
	txt := r.Products[0].UpdateText
	if strings.Contains(txt, "已是最新") {
		t.Fatalf("过期缓存不得显示已是最新: %s", txt)
	}
	if !strings.Contains(txt, "过期") {
		t.Fatalf("应标记未知过期: %s", txt)
	}
}

func TestExcludeToolsAndCommons(t *testing.T) {
	root := t.TempDir()
	tools := filepath.Join(root, "PinMing", "PMSS", "品茗盒子+", "Tools", "LockTool")
	os.MkdirAll(tools, 0o755)
	lock := filepath.Join(tools, "LockTool.exe")
	os.WriteFile(lock, []byte("l"), 0o755)
	boxDir := filepath.Join(root, "PinMing", "PMSS", "品茗盒子+")
	os.WriteFile(filepath.Join(boxDir, "PmNet.exe"), []byte("n"), 0o755)
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{
		soft("读锁", tools, "LockTool.exe", 99, "1"),
		soft("盒子", boxDir, "PMBox.exe", 0, "2"),
		soft("网络", boxDir, "PmNet.exe", 0, "1"),
	}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.ExtraEXEs = []string{lock, filepath.Join(boxDir, "PmNet.exe")}
	r := e.run(context.Background())
	if len(r.Products) != 0 {
		t.Fatalf("公共组件/Tools 不应计入业务: %+v", r.Products)
	}
	if !r.Commons[0].Installed {
		t.Fatal("盒子应在公共组件")
	}
}

func TestBrokenJSON(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "PinMing", "PMSS", "品茗盒子+", "datas")
	os.MkdirAll(dir, 0o755)
	box := filepath.Join(filepath.Dir(dir), "PMBox.exe")
	os.WriteFile(box, []byte("b"), 0o755)
	os.WriteFile(filepath.Join(dir, "soft_dic.cache"), []byte("not-json{"), 0o644)
	e := isolatedEnv()
	e.Hint = box
	r := e.run(context.Background())
	if r.CacheReadable {
		t.Fatal("损坏 JSON 不应可读")
	}
	if r.Box.CacheError == "" {
		t.Fatal("应有解析错误")
	}
	if len(r.Products) != 0 {
		t.Fatalf("损坏缓存不应出产品: %+v", r.Products)
	}
}

func TestBoxNotInstalled(t *testing.T) {
	e := isolatedEnv()
	r := e.run(context.Background())
	if r.Box.Installed || r.CacheReadable {
		t.Fatal("未装盒子不应标记已安装/已读缓存")
	}
	if r.Commons[0].Installed {
		t.Fatal("公共组件盒子应为未安装")
	}
	e2 := isolatedEnv()
	e2.ExtraEXEs = nil
	root := t.TempDir()
	app := filepath.Join(root, "X")
	os.MkdirAll(app, 0o755)
	exe := filepath.Join(app, "PMSS.exe")
	os.WriteFile(exe, []byte("x"), 0o755)
	e2.ExtraEXEs = []string{exe}
	r2 := e2.run(context.Background())
	if r2.DiscoveredCount != 1 || r2.Products[0].PMBoxVisibility != PMBoxUnavailable {
		t.Fatalf("无盒子时应 box_unavailable: %+v", r2.Products)
	}
}

func TestCancelScanKeepsCacheResults(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "A")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, "PMSS.exe"), []byte("x"), 0o755)
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{
		soft("胜算", appDir, "PMSS.exe", 1, "1"),
	}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	e.Drives = func() []string { return []string{root} }
	e.ReadDir = func(string) ([]os.DirEntry, error) {
		t.Fatal("取消后不应再扫目录")
		return nil, context.Canceled
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := e.run(ctx)
	if r.InstalledCount != 1 {
		t.Fatalf("取消扫描应保留缓存结果: %+v", r)
	}
	if r.ScanWarning == "" {
		t.Fatal("应有扫描取消/超时提示")
	}
}

func TestDoNotUseBSuccess(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "A")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, "PMSS.exe"), []byte("x"), 0o755)
	item := soft("胜算", appDir, "PMSS.exe", 1, "1")
	item.Success = false
	box := writeBox(t, root, PMBoxSoftDictionary{SoftList: []PMBoxSoftware{item}}, time.Time{})
	e := isolatedEnv()
	e.Hint = box
	r := e.run(context.Background())
	if r.InstalledCount != 1 {
		t.Fatal("不得用 bSuccess 判断安装")
	}
}

func TestDirScanAndTimeout(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "PinMing", "Foo")
	os.MkdirAll(dest, 0o755)
	os.WriteFile(filepath.Join(dest, "PMSS.exe"), []byte("x"), 0o755)
	named := filepath.Join(root, "品茗施工")
	os.MkdirAll(named, 0o755)
	os.WriteFile(filepath.Join(named, "Wocai.exe"), []byte("w"), 0o755)
	e := isolatedEnv()
	e.Drives = func() []string { return []string{root} }
	r := e.run(context.Background())
	if r.DiscoveredCount < 2 {
		t.Fatalf("定点扫描应找到已知 EXE: %+v", r.Products)
	}

	e2 := isolatedEnv()
	e2.ScanTimeout = time.Nanosecond
	e2.Drives = func() []string { return []string{root} }
	r2 := e2.run(context.Background())
	if r2.ScanWarning == "" {
		t.Fatal("超时或立即到期应有扫描提示")
	}
}

func TestParseLnkTarget(t *testing.T) {
	target := `C:\PinMing\App\PMSS.exe`
	data := buildTestLnk(target)
	got, err := parseLnkTarget(data)
	if err != nil {
		t.Fatal(err)
	}
	if got != target {
		t.Fatalf("got %q", got)
	}
}

func TestBSuccessIgnoredAndCandidateFilter(t *testing.T) {
	if isPMBoxInstallCandidate(PMBoxSoftware{IsMainVersion: false, InstallLocation: "a", ExeName: "b"}) {
		t.Fatal("非主版本不应作为候选")
	}
	if !CanLaunch(InstallVerified) || CanLaunch(InstallStale) || CanLaunch(InstallDriveOffline) {
		t.Fatal("启动条件不对")
	}
}

func buildTestLnk(target string) []byte {
	const hdr = 0x4C
	volSize := 0x10
	localOff := 0x1C + volSize
	suffixOff := localOff + len(target) + 1
	infoSize := suffixOff + 1
	data := make([]byte, hdr+infoSize)
	binary.LittleEndian.PutUint32(data[0:4], 0x4C)
	binary.LittleEndian.PutUint32(data[0x14:0x18], 0x02)
	info := data[hdr:]
	binary.LittleEndian.PutUint32(info[0:4], uint32(infoSize))
	binary.LittleEndian.PutUint32(info[4:8], 0x1C)
	binary.LittleEndian.PutUint32(info[8:12], 1)
	binary.LittleEndian.PutUint32(info[12:16], 0x1C)
	binary.LittleEndian.PutUint32(info[16:20], uint32(localOff))
	binary.LittleEndian.PutUint32(info[24:28], uint32(suffixOff))
	binary.LittleEndian.PutUint32(info[0x1C:0x20], uint32(volSize))
	binary.LittleEndian.PutUint32(info[0x20:0x24], 3)
	binary.LittleEndian.PutUint32(info[0x28:0x2C], 0x10)
	copy(info[localOff:], target)
	return data
}
