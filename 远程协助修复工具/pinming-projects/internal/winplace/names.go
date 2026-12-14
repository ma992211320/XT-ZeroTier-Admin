// Package winplace 在「此电脑 → 网络位置」里添加/改写 XT 共享入口。
//
// 只管理带 .xt-place 标记的项，不动用户自己的网络位置。
package winplace

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MarkerName 入口目录里的隐藏标记文件名。
const MarkerName = ".xt-place"

// ShortcutPrefix 网络位置显示名前缀。
const ShortcutPrefix = "XT-"

// Place 一个共享对应的网络位置。
type Place struct {
	ID   string
	Name string
}

// ShortcutName 网络位置文件夹名。
func ShortcutName(shareName string) string {
	n := sanitizeFile(shareName)
	if n == "" {
		n = "共享"
	}
	if utf8.RuneCountInString(n) > 80 {
		rs := []rune(n)
		n = string(rs[:80])
	}
	return ShortcutPrefix + n
}

func sanitizeFile(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	s := strings.TrimRight(b.String(), " .")
	return s
}

// DataDir 用户端本地数据目录。
func DataDir() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "PinmingProjects")
	}
	if d := os.Getenv("APPDATA"); d != "" {
		return filepath.Join(d, "PinmingProjects")
	}
	return filepath.Join(os.TempDir(), "PinmingProjects")
}

// PlacesDir 关掉用户端后点开网络位置看到的占位目录根。
func PlacesDir() string {
	return filepath.Join(DataDir(), "places")
}

func placeholderDir(shareName string) string {
	n := sanitizeFile(shareName)
	if n == "" {
		n = "共享"
	}
	return filepath.Join(PlacesDir(), n)
}

func statePath() string {
	return filepath.Join(DataDir(), "place.json")
}

func networkShortcutsDir() string {
	app := os.Getenv("APPDATA")
	if app == "" {
		return ""
	}
	return filepath.Join(app, "Microsoft", "Windows", "Network Shortcuts")
}

// LiveUNC 资源管理器里指向本机 WebDAV 某共享的 UNC。
// 必须用 UNC：WScript.Shell 的 TargetPath 不认 http://，中文也不能做百分号编码。
func LiveUNC(port int, shareName string) string {
	if port <= 0 {
		return ""
	}
	name := strings.TrimSpace(shareName)
	if name == "" {
		return ""
	}
	return `\\127.0.0.1@` + itoa(port) + `\DavWWWRoot\` + name
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var a [12]byte
	i := len(a)
	for n > 0 {
		i--
		a[i] = byte('0' + n%10)
		n /= 10
	}
	return string(a[i:])
}
