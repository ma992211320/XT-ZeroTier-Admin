package pminstall

import (
	"path/filepath"
	"strings"
)

var excludedExecutables = map[string]bool{
	"pmbox.exe":            true,
	"pmnet.exe":            true,
	"locktool.exe":         true,
	"readlock.exe":         true,
	"appupdater.exe":       true,
	"hostseditor.exe":      true,
	"excelcomparetool.exe": true,
}

var knownBusinessExes = map[string]bool{
	"pmss.exe":                   true,
	"pmss0.exe":                  true,
	"pmss8.exe":                  true,
	"pmssjs.exe":                 true,
	"pmssgs.exe":                 true,
	"pmjs.exe":                   true,
	"pmsjzs.exe":                 true,
	"pmjdk.exe":                  true,
	"wocai.exe":                  true,
	"mzcloud.exe":                true,
	"pinmingcad.exe":             true,
	"pinmingcadzw.exe":           true,
	"pinmingaz.exe":              true,
	"pinmingsz.exe":              true,
	"bimslmainwindow21_x64.exe":  true,
	"hyplatform.exe":             true,
	"pmsstb.exe":                 true,
	"pmtenderfree.exe":           true,
}

var knownBusinessList = []string{
	"PMSS.exe", "PMSS0.exe", "PMSS8.exe", "PMSSJS.exe", "PMSSGS.exe",
	"PMJS.exe", "PMSJZS.exe", "PMJDK.exe", "Wocai.exe", "MZCloud.exe",
	"PinMingCAD.exe", "PinMingCADZw.exe", "PinMingAz.exe", "PinMingSz.exe",
	"BIMSLMainWindow21_x64.exe", "hyplatform.exe", "PMSSTB.exe", "PMTenderFree.exe",
}

var skipDirNames = map[string]bool{
	"$recycle.bin": true,
	"windows":      true,
	"programdata":  true,
	"users":        true,
	"temp":         true,
	"tmp":          true,
	"tools":        true,
	"cef":          true,
}

func baseNameLower(p string) string {
	b := filepath.Base(strings.ReplaceAll(p, "\\", "/"))
	return strings.ToLower(b)
}

func isKnownBusiness(name string) bool {
	return knownBusinessExes[strings.ToLower(filepath.Base(name))]
}

func isExcludedName(name string) bool {
	n := strings.ToLower(filepath.Base(name))
	if n == "" {
		return true
	}
	if excludedExecutables[n] {
		return true
	}
	if strings.HasPrefix(n, "unins") && strings.HasSuffix(n, ".exe") {
		return true
	}
	if strings.Contains(n, "uninstall") || strings.Contains(n, "uninst") {
		return true
	}
	if strings.Contains(n, "cef") && strings.Contains(n, "subprocess") {
		return true
	}
	return false
}

func slashNorm(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "/", "\\")
	for strings.Contains(p, `\\`) {
		if strings.HasPrefix(p, `\\`) {
			rest := strings.ReplaceAll(p[2:], `\\`, `\`)
			p = `\\` + rest
			break
		}
		p = strings.ReplaceAll(p, `\\`, `\`)
	}
	return strings.TrimRight(p, `\`)
}

func normalizePath(p string) string {
	return strings.ToUpper(slashNorm(p))
}

func productKey(softType int, exePath string) string {
	return strings.TrimSpace(itoa(softType) + "|" + normalizePath(exePath))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func volumeName(path string) string {
	p := slashNorm(path)
	if len(p) >= 2 && p[1] == ':' {
		return strings.ToUpper(p[:2])
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\`
	}
	return filepath.VolumeName(path)
}

func joinInstall(dir, name string) string {
	dir = strings.TrimSpace(dir)
	name = strings.TrimSpace(name)
	if dir == "" {
		return name
	}
	if name == "" {
		return slashNorm(dir)
	}
	d := slashNorm(dir)
	if looksWindowsPath(d) {
		return d + `\` + name
	}
	return filepath.Clean(filepath.Join(dir, name))
}

func looksWindowsPath(p string) bool {
	p = slashNorm(p)
	return len(p) >= 2 && p[1] == ':'
}

func pathParts(p string) []string {
	s := strings.ToLower(slashNorm(p))
	raw := strings.Split(s, `\`)
	out := raw[:0]
	for _, part := range raw {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func skipOSTempPrefix(parts []string) int {
	// Unix 测试常用 /tmp 或 /var/tmp，不当作安装残留。
	if len(parts) >= 1 && parts[0] == "tmp" {
		return 1
	}
	if len(parts) >= 2 && parts[0] == "var" && parts[1] == "tmp" {
		return 2
	}
	return 0
}

func hasTempResidue(p string) bool {
	parts := pathParts(p)
	for _, part := range parts[skipOSTempPrefix(parts):] {
		if part == "temp" || part == "tmp" {
			return true
		}
	}
	return false
}

func isExcludedPath(p string) bool {
	s := strings.ToLower(slashNorm(p))
	if s == "" {
		return true
	}
	if strings.Contains(s, `\品茗盒子+\tools\`) || strings.Contains(s, `\品茗盒子+\cef\`) {
		return true
	}
	if strings.Contains(s, `$recycle.bin`) {
		return true
	}
	return hasTempResidue(p)
}

func isJunkPath(p string) bool {
	s := strings.ToLower(slashNorm(p))
	if strings.Contains(s, `$recycle.bin`) {
		return true
	}
	return hasTempResidue(p)
}

func skipDirName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return skipDirNames[n]
}

func shouldSkipDir(dir string) bool {
	s := strings.ToLower(slashNorm(dir))
	if strings.Contains(s, `$recycle.bin`) {
		return true
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(dir, "\\", "/")))
	return skipDirNames[base]
}

func containsPinming(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	return strings.Contains(s, "品茗") || strings.Contains(strings.ToLower(s), "pinming")
}

func stripIconIndex(icon string) string {
	icon = strings.TrimSpace(icon)
	icon = strings.Trim(icon, `"`)
	if i := strings.LastIndex(icon, ","); i > 1 {
		icon = icon[:i]
	}
	return strings.TrimSpace(icon)
}

func dirOf(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	n := slashNorm(p)
	if looksWindowsPath(n) {
		if i := strings.LastIndex(n, `\`); i >= 0 {
			return n[:i]
		}
		return n
	}
	return filepath.Dir(filepath.FromSlash(strings.ReplaceAll(p, "\\", "/")))
}

func baseOf(p string) string {
	p = slashNorm(p)
	if i := strings.LastIndex(p, `\`); i >= 0 {
		return p[i+1:]
	}
	return filepath.Base(p)
}
