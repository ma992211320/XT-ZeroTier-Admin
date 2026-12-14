//go:build windows

package pmpath

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// logicalDrives 枚举实际存在的本地盘（固定盘+可移动盘；跳过光驱/网络盘/内存盘）。
func logicalDrives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{`C:\`, `D:\`, `E:\`, `F:\`}
	}
	var drives []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		switch windows.GetDriveType(p) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE:
			drives = append(drives, root)
		}
	}
	return drives
}

// pinmingProducts 扫卸载表里的品茗系产品。
// DisplayName 含「品茗」或「PinMing」的都收（品茗盒子、品茗施工平台等装的 PMSS 结构一致）。
// 只登记填了 InstallLocation 的项——没有目录对定位 RockTool 没用。
func pinmingProducts() []Product {
	var out []Product
	seen := map[string]bool{}
	for _, root := range []struct {
		key  registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	} {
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
			sk.Close()
			if loc == "" || !isPinmingName(name) {
				continue
			}
			key := strings.ToLower(name + "|" + loc)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Product{Name: name, Version: ver, Location: loc})
		}
	}
	return out
}

func registryToolDirs(tool string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range pinmingProducts() {
		// InstallLocation 可能是 ...\PMSS\品茗盒子+ 或 ...\PMSS，两种都试
		for _, g := range []string{
			filepath.Join(p.Location, "Tools", tool),
			filepath.Join(p.Location, "*", "Tools", tool),
		} {
			if !seen[g] {
				seen[g] = true
				out = append(out, g)
			}
		}
	}
	return out
}

// registryRockToolDirs 由卸载表里的品茗安装目录拼出 RockTool 目录 glob。
func registryRockToolDirs() []string { return registryToolDirs("RockTool") }

// registryLockToolDirs 由卸载表里的品茗安装目录拼出 LockTool 目录 glob。
func registryLockToolDirs() []string { return registryToolDirs("LockTool") }
