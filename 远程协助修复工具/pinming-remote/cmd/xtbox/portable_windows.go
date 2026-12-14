//go:build windows

package main

// 绿色版与安装版并存：开机自启（注册表 Run）指向绿色版时，改到安装版并删掉绿色版。

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runRoot = `Software\Microsoft\Windows\CurrentVersion\Run`

var runViews = []struct {
	name  string
	root  registry.Key
	flags uint32
}{
	{"HKCU", registry.CURRENT_USER, 0},
	{"HKLM", registry.LOCAL_MACHINE, registry.WOW64_64KEY},
	{"HKLM32", registry.LOCAL_MACHINE, registry.WOW64_32KEY},
}

func runView(name string) (registry.Key, uint32, bool) {
	for _, v := range runViews {
		if v.name == name {
			return v.root, v.flags, true
		}
	}
	return 0, 0, false
}

func listRunEntries() []runEntry {
	var out []runEntry
	for _, v := range runViews {
		k, err := registry.OpenKey(v.root, runRoot, registry.QUERY_VALUE|v.flags)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		for _, n := range names {
			if s, _, err := k.GetStringValue(n); err == nil && strings.TrimSpace(s) != "" {
				out = append(out, runEntry{Root: v.name, Name: n, Value: s})
			}
		}
		k.Close()
	}
	return out
}

// originalFilename 程序版本信息里的原始文件名；读不到返回空。
func originalFilename(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])) != nil {
		return ""
	}
	var tr *[2]uint16
	var n uint32
	langs := []string{"080404b0", "040904b0"}
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &n) == nil && n >= 4 {
		langs = append([]string{fmt.Sprintf("%04x%04x", tr[0], tr[1])}, langs...)
	}
	for _, l := range langs {
		var p *uint16
		if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\StringFileInfo\`+l+`\OriginalFilename`, unsafe.Pointer(&p), &n) == nil && n > 0 {
			return windows.UTF16PtrToString(p)
		}
	}
	return ""
}

// portableEntries 指向这个软件绿色版的自启项。installedExe 是安装版程序，dirs 是各渠道的安装目录。
func portableEntries(exeName, installedExe string, dirs ...string) []runEntry {
	var out []runEntry
	for _, e := range listRunEntries() {
		target, _ := splitCommand(expandEnv(e.Value))
		if _, err := os.Stat(target); err != nil {
			continue
		}
		if isPortableOf(target, originalFilename(target), exeName, installedExe, dirs...) {
			out = append(out, e)
		}
	}
	return out
}

// fixRunEntry 把一项自启改成安装版；同名项在本机级已指向安装版时直接删掉当前用户这项，免得开机启动两次。
func fixRunEntry(e runEntry, installedExe string) error {
	root, flags, ok := runView(e.Root)
	if !ok {
		return errors.New("自启位置不对")
	}
	k, err := registry.OpenKey(root, runRoot, registry.SET_VALUE|registry.QUERY_VALUE|flags)
	if err != nil {
		return err
	}
	defer k.Close()
	if e.Root == "HKCU" {
		for _, m := range listRunEntries() {
			if m.Root != "HKCU" && strings.EqualFold(m.Name, e.Name) {
				if t, _ := splitCommand(expandEnv(m.Value)); sameWinPath(t, installedExe) {
					return k.DeleteValue(e.Name)
				}
			}
		}
	}
	return k.SetStringValue(e.Name, runCommand(installedExe, e.Value))
}

// killExe 结束本机以这个程序文件运行的进程，返回结束了几个。
func killExe(path string) int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	killed := 0
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pe.ProcessID)
		if e != nil {
			continue
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil && sameWinPath(windows.UTF16ToString(buf[:n]), path) {
			if windows.TerminateProcess(h, 0) == nil {
				_, _ = windows.WaitForSingleObject(h, 5000)
				killed++
			}
		}
		windows.CloseHandle(h)
	}
	return killed
}

// installedExeOf 所选渠道安装版的程序路径和各渠道的安装目录。
func installedExeOf(app catalogApp, ch string) (string, []string) {
	rk, rn := app.regFor(ch)
	exe := resolveExe(app.exeFor(ch), findInstalled(rk, rn))
	dirs := []string{findInstalled(app.RegKey, app.RegName).Location}
	if app.separateBeta() {
		dirs = append(dirs, findInstalled(app.BetaRegKey, "").Location)
	}
	if exe != "" {
		dirs = append(dirs, winDir(exe))
	}
	return exe, dirs
}

// portableView 卡片上要不要提示删绿色版。
func portableView(app catalogApp, ch string, st settings) *PortableView {
	exe, dirs := installedExeOf(app, ch)
	if exe == "" {
		return nil
	}
	es := portableEntries(app.exeFor(ch), exe, dirs...)
	if len(es) == 0 {
		return nil
	}
	target, _ := splitCommand(expandEnv(es[0].Value))
	sig := strings.ToLower(target)
	return &PortableView{Exe: target, Sig: sig, Kept: st.PortableKept[app.Key] == sig}
}

// fixPortableAdmin 管理员进程里改本机级的自启项：自己重新查安装版和绿色版，不用外面传的路径。
func fixPortableAdmin(key, regKey, regName, exeName string) error {
	app := catalogApp{Key: key, RegKey: regKey, RegName: regName, ExeName: exeName}
	exe, dirs := installedExeOf(app, "stable")
	if exe == "" {
		return errors.New("没找到安装版")
	}
	for _, e := range portableEntries(exeName, exe, dirs...) {
		if e.Root != "HKCU" {
			if err := fixRunEntry(e, exe); err != nil {
				return err
			}
		}
	}
	return nil
}

// RemovePortable 开机自启改到安装版、结束正在运行的绿色版、删除绿色版程序文件；绿色版在运行就顺手打开安装版。
func (a *App) RemovePortable(key string) string {
	app, err := a.app(key)
	if err != nil {
		return err.Error()
	}
	ch := a.view(app, loadSettings(), "").Channel
	exe, dirs := installedExeOf(app, ch)
	if exe == "" {
		return "没找到" + app.Name + "的安装版，不能删绿色版"
	}
	es := portableEntries(app.exeFor(ch), exe, dirs...)
	if len(es) == 0 {
		return "开机自启里已经没有绿色版了"
	}
	needAdmin := false
	files := map[string]bool{}
	for _, e := range es {
		t, _ := splitCommand(expandEnv(e.Value))
		files[t] = true
		if e.Root != "HKCU" {
			needAdmin = true
			continue
		}
		if err := fixRunEntry(e, exe); err != nil {
			return "改开机自启没有成功：" + err.Error()
		}
	}
	if needAdmin {
		rk, rn := app.regFor(ch)
		if err := runAdmin("box-fix-run", []string{app.Key, rk, rn, app.exeFor(ch)}, 2*time.Minute); err != nil {
			return "改开机自启没有成功：" + err.Error()
		}
	}
	running := 0
	var left []string
	for f := range files {
		running += killExe(f)
		var rmErr error
		for i := 0; i < 5; i++ {
			if rmErr = os.Remove(f); rmErr == nil || os.IsNotExist(rmErr) {
				rmErr = nil
				break
			}
			time.Sleep(time.Second)
		}
		if rmErr != nil {
			left = append(left, f)
		}
	}
	_ = changeSettings(func(st *settings) { delete(st.PortableKept, key) })
	if running > 0 {
		_ = openPath(exe)
	}
	if len(left) > 0 {
		return "开机自启已改为安装版，但绿色版文件删不掉，请手动删除：" + strings.Join(left, "；")
	}
	return ""
}

// KeepPortable 保留绿色版：同一路径不再提示。
func (a *App) KeepPortable(key, sig string) {
	_ = changeSettings(func(st *settings) { st.PortableKept[key] = sig })
}
