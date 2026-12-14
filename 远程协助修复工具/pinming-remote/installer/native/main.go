//go:build windows

// Native beta-only installer. No Wine/Inno runtime is required to build this package.
package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Payload is populated only in the temporary publish staging directory.
//
//go:embed payload/assist.exe payload/WebViewSetup.exe
var payload embed.FS
var Version = "CS3.0.1"
var windowsSysProcAttr = syscall.SysProcAttr{HideWindow: true}

const appName = "XT远程修复助手（测试版）"
const exeName = "PinmingRemoteAssistBeta.exe"
const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PinmingRemoteAssistBeta`

const dirName = "PinmingRemoteAssistBeta"

func defaultDir() string { return filepath.Join(os.Getenv("ProgramFiles"), dirName) }

// installedDir is where an earlier install put the app, or "" if none. Only a
// folder named dirName is accepted, so uninstall never removes anything else.
func installedDir() string {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, uninstallKey, registry.QUERY_VALUE)
	if e != nil {
		return ""
	}
	defer k.Close()
	d, _, e := k.GetStringValue("InstallLocation")
	if e != nil || !strings.EqualFold(filepath.Base(d), dirName) || !filepath.IsAbs(d) {
		return ""
	}
	return d
}

type browseInfo struct {
	owner       uintptr
	root        uintptr
	displayName *uint16
	title       *uint16
	flags       uint32
	callback    uintptr
	lParam      uintptr
	image       int32
}

// pickFolder shows the Windows folder picker; "" when cancelled.
func pickFolder(title string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := windows.NewLazySystemDLL("ole32.dll")
	ole.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	defer ole.NewProc("CoUninitialize").Call()
	shell := windows.NewLazySystemDLL("shell32.dll")
	name := make([]uint16, windows.MAX_PATH)
	t, _ := windows.UTF16PtrFromString(title)
	bi := browseInfo{displayName: &name[0], title: t, flags: 0x1 | 0x40} // BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE
	pidl, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer ole.NewProc("CoTaskMemFree").Call(pidl)
	buf := make([]uint16, windows.MAX_PATH)
	if r, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(pidl, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// chooseDir asks where to install; an update keeps the existing folder.
// ok is false when the user cancels.
func chooseDir() (string, bool) {
	if d := installedDir(); d != "" {
		return d, true
	}
	dir := defaultDir()
	for {
		switch message("安装位置：\n"+dir+"\n\n是：安装到这个位置\n否：选择其他文件夹\n取消：退出安装", 0x23) {
		case 6:
			return dir, true
		case 7:
			if picked := pickFolder("选择安装位置（会在其中新建 " + dirName + " 文件夹）"); picked != "" {
				dir = filepath.Join(picked, dirName)
			}
		default:
			return "", false
		}
	}
}
func message(text string, flags uintptr) uintptr {
	title, _ := windows.UTF16PtrFromString(appName)
	body, _ := windows.UTF16PtrFromString(text)
	r, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), flags)
	return r
}
func run(limit time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.SysProcAttr = &windowsSysProcAttr
	b, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s：%w %s", name, err, strings.TrimSpace(string(b)))
	}
	return nil
}
func quotePS(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func webViewInstalled() bool {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		paths, _ := filepath.Glob(filepath.Join(base, "Microsoft", "EdgeWebView", "Application", "*", "msedgewebview2.exe"))
		if len(paths) > 0 {
			return true
		}
	}
	return false
}
func writePayload(name, dest string) error {
	b, e := payload.ReadFile(name)
	if e != nil {
		return e
	}
	return os.WriteFile(dest, b, 0755)
}
func shortcutPath() string { return filepath.Join(os.Getenv("PUBLIC"), "Desktop", appName+".lnk") }

// oldShortcuts are the links created before the rename to XT远程修复助手.
func oldShortcuts() []string {
	const old = "品茗远程协助诊断（测试版）.lnk"
	return []string{
		filepath.Join(os.Getenv("PUBLIC"), "Desktop", old),
		filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs`, old),
	}
}

// startMenuPath is the all-users Start menu entry, so the app is also found by
// Start search, not only via the desktop shortcut.
func startMenuPath() string {
	return filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs`, appName+".lnk")
}
// install: quiet (/SILENT, used by in-app update) skips the questions but still
// reports where the files went; veryQuiet (/VERYSILENT) shows nothing.
func install(quiet, veryQuiet bool) error {
	silent := quiet || veryQuiet
	if !silent && message("将安装独立测试版 "+Version+"。\n\n新增远程桌面协助：设备码连接，密码或对方同意后控制。\n远程协助使用XT远程组件（基于 RustDesk 定制，内置本站服务器），首次使用时从本站下载，并会卸载电脑上的官方 RustDesk。\n\n网络锁连接沿用原流程。正式版和锁主机 Agent 保持原样。\n\n是否继续？", 0x24) != 6 {
		return nil
	}
	if !webViewInstalled() {
		f, e := os.CreateTemp("", "pm-beta-webview-*.exe")
		if e != nil {
			return e
		}
		temp := f.Name()
		_ = f.Close()
		defer os.Remove(temp)
		if e = writePayload("payload/WebViewSetup.exe", temp); e != nil {
			return e
		}
		if e = run(8*time.Minute, temp, "/silent", "/install"); e != nil {
			return fmt.Errorf("界面运行环境安装失败，请检查网络后重试：%w", e)
		}
		if !webViewInstalled() {
			return fmt.Errorf("未检测到 WebView2 运行环境，请安装运行环境后重新运行测试版安装包")
		}
	}
	dir := installedDir()
	if dir == "" {
		dir = defaultDir()
	}
	if !silent {
		var ok bool
		if dir, ok = chooseDir(); !ok {
			return nil
		}
	}
	if e := os.MkdirAll(dir, 0755); e != nil {
		return e
	}
	// Update/replace only this beta's process, never the stable assist or Agent.
	_ = run(15*time.Second, "taskkill", "/f", "/im", exeName)
	dest := filepath.Join(dir, exeName)
	var e error
	for i := 0; i < 10; i++ {
		e = writePayload("payload/assist.exe", dest)
		if e == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if e != nil {
		return fmt.Errorf("写入测试版失败：%w", e)
	}
	self, e := os.Executable()
	if e != nil {
		return e
	}
	b, e := os.ReadFile(self)
	if e != nil {
		return e
	}
	uninstaller := filepath.Join(dir, "unins000.exe")
	if e = os.WriteFile(uninstaller, b, 0755); e != nil {
		return e
	}
	k, _, e := registry.CreateKey(registry.LOCAL_MACHINE, uninstallKey, registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	values := map[string]string{"DisplayName": appName, "DisplayVersion": Version, "InstallLocation": dir, "DisplayIcon": dest, "Publisher": "品茗协助工具", "UninstallString": `"` + uninstaller + `" /uninstall`}
	for n, v := range values {
		if e = k.SetStringValue(n, v); e != nil {
			return e
		}
	}
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	for _, p := range oldShortcuts() {
		_ = os.Remove(p)
	}
	script := ""
	for _, link := range []string{shortcutPath(), startMenuPath()} {
		script += "$s=(New-Object -ComObject WScript.Shell).CreateShortcut(" + quotePS(link) + ");$s.TargetPath=" + quotePS(dest) + ";$s.WorkingDirectory=" + quotePS(dir) + ";$s.Save();"
	}
	if e = run(20*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", script); e != nil {
		return fmt.Errorf("程序已安装，但创建快捷方式失败：%w", e)
	}
	if !veryQuiet {
		remoteDir := filepath.Join(os.Getenv("APPDATA"), "PinmingRemoteAssistBeta", "remote-desktop")
		summary := "测试版 " + Version + " 安装完成。\n\n" +
			"安装位置：" + dir + "\n" +
			"  " + exeName + "（主程序）\n" +
			"  unins000.exe（卸载程序）\n" +
			"快捷方式：桌面、开始菜单「" + appName + "」\n" +
			"卸载入口：控制面板 → 程序和功能\n\n" +
			"远程协助组件：首次点「准备远程组件」时下载到\n  " + remoteDir + "\n" +
			"再次点「打开远程窗口」会弹一次管理员确认，安装后台服务到\n  " +
			filepath.Join(os.Getenv("ProgramFiles"), "PinmingRemote") + "\n" +
			"之后开机自动在线，不用打开远程窗口。\n\n点击“是”立即打开。"
		if message(summary, 0x24) != 6 {
			return nil
		}
	}
	return exec.Command("explorer.exe", dest).Start()
}
func uninstall(cleanup bool) error {
	if !cleanup {
		if message("仅卸载XT远程修复助手测试版。\n\n卸载前请在远程窗口结束远程会话。\n\n正式版、ZeroTier 和品茗软件保持原样。\n账号绑定及授权由后台管理，卸载不会延长或取消购买期限。\n\n是否卸载？", 0x24) != 6 {
			return nil
		}
		self, e := os.Executable()
		if e != nil {
			return e
		}
		b, e := os.ReadFile(self)
		if e != nil {
			return e
		}
		f, e := os.CreateTemp("", "pm-beta-uninstall-*.exe")
		if e != nil {
			return e
		}
		p := f.Name()
		_ = f.Close()
		if e = os.WriteFile(p, b, 0755); e != nil {
			return e
		}
		return exec.Command(p, "/cleanup").Start()
	}
	time.Sleep(2 * time.Second)
	_ = run(10*time.Second, "taskkill", "/f", "/im", exeName)
	// The remote component's boot-time service goes with the app.
	// CS3.2.0/3.2.1 left the program named rustdesk.exe there.
	for _, name := range []string{"PinmingRemote.exe", "rustdesk.exe"} {
		remote := filepath.Join(os.Getenv("ProgramFiles"), "PinmingRemote", name)
		if _, e := os.Stat(remote); e == nil {
			_ = run(2*time.Minute, remote, "--uninstall")
			break
		}
	}
	dir := installedDir()
	if dir == "" {
		dir = defaultDir()
	}
	if filepath.Base(dir) != dirName {
		return fmt.Errorf("卸载路径无效")
	}
	if e := os.RemoveAll(dir); e != nil {
		return e
	}
	_ = os.Remove(shortcutPath())
	_ = os.Remove(startMenuPath())
	for _, p := range oldShortcuts() {
		_ = os.Remove(p)
	}
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, uninstallKey)
	removeUserData()
	message("测试版已卸载。", 0x40)
	return nil
}
func main() {
	quiet, veryQuiet, remove, cleanup := false, false, false, false
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "/silent":
			quiet = true
		case "/verysilent":
			veryQuiet = true
		case "/uninstall":
			remove = true
		case "/cleanup":
			remove = true
			cleanup = true
		}
	}
	var err error
	if remove {
		err = uninstall(cleanup)
	} else {
		err = install(quiet, veryQuiet)
	}
	if err != nil {
		message(err.Error(), 0x10)
		os.Exit(1)
	}
}

// removeUserData 卸载干净：测试版的配置、远程组件下载、日志都删掉，只留 assist-session.dat（本机设备身份，
// 激活码授权按它认电脑）。正式版不在了，和它共用的工具缓存、日志目录也一起清。ZeroTier 和品茗软件不动。
func removeUserData() {
	app := os.Getenv("APPDATA")
	if app == "" {
		return
	}
	clear := func(dir string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.Name() != "assist-session.dat" {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	clear(filepath.Join(app, dirName))
	stable := `Software\Microsoft\Windows\CurrentVersion\Uninstall\{8E1B2A64-9C1F-4A57-B0D6-52A3E7C4F9D1}_is1`
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, stable, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		k.Close()
		return
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, stable, registry.QUERY_VALUE|registry.WOW64_32KEY); err == nil {
		k.Close()
		return
	}
	clear(filepath.Join(app, "PinmingRemoteAssist"))
	_ = os.RemoveAll(filepath.Join(os.Getenv("ProgramFiles"), "PinmingRemote"))
}
