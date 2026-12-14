//go:build windows

package pminstall

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"pinming-remote/internal/pmpath"
)

func logicalDrives() []string { return pmpath.LogicalDrives() }

func defaultVolumeOK(path string) bool {
	vol := volumeName(path)
	if vol == "" {
		return false
	}
	if vol == `\\` {
		return false
	}
	root := vol + `\`
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	switch windows.GetDriveType(p) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return true
	default:
		return false
	}
}

func fileVersion(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return ""
	}
	var info *windows.VS_FIXEDFILEINFO
	var infolen uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&info), &infolen); err != nil || info == nil {
		return ""
	}
	ms, ls := info.FileVersionMS, info.FileVersionLS
	return formatFileVer(ms>>16, ms&0xffff, ls>>16, ls&0xffff)
}

func formatFileVer(a, b, c, d uint32) string {
	return uitoa(a) + "." + uitoa(b) + "." + uitoa(c) + "." + uitoa(d)
}

func uitoa(v uint32) string {
	if v == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func listProcessImages() []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}
	var out []string
	for {
		if img := processImage(pe.ProcessID); img != "" {
			out = append(out, img)
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return out
}

func processImage(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [windows.MAX_PATH]uint16
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func listUninstall() []UninstallEntry {
	var out []UninstallEntry
	seen := map[string]bool{}
	roots := []struct {
		key  registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	for _, root := range roots {
		k, err := registry.OpenKey(root.key, root.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, sub := range subs {
			sk, err := registry.OpenKey(root.key, root.path+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			name, _, _ := sk.GetStringValue("DisplayName")
			loc, _, _ := sk.GetStringValue("InstallLocation")
			ver, _, _ := sk.GetStringValue("DisplayVersion")
			pub, _, _ := sk.GetStringValue("Publisher")
			icon, _, _ := sk.GetStringValue("DisplayIcon")
			sk.Close()
			if name == "" && loc == "" && icon == "" {
				continue
			}
			key := strings.ToLower(name + "|" + loc + "|" + icon)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, UninstallEntry{
				Name: name, Version: ver, Publisher: pub,
				Location: loc, DisplayIcon: icon,
			})
		}
	}
	return out
}

func shortcutDirs() []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	add(filepath.Join(os.Getenv("PUBLIC"), "Desktop"))
	add(filepath.Join(os.Getenv("USERPROFILE"), "Desktop"))
	add(filepath.Join(os.Getenv("PROGRAMDATA"), "Microsoft", "Windows", "Start Menu"))
	add(filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu"))
	return out
}
