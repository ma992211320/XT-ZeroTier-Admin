// Package winplace 在「此电脑 → 网络位置」里添加/改写 XT 共享入口。
//
// 只管理带 .xt-place 标记的项，不动用户自己的网络位置。
package winplace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

type shortcutMarker struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Scope string `json:"scope,omitempty"`
	Live  bool   `json:"live,omitempty"`
}

// ScopePath identifies a storage on the local WebDAV server even if ports are reused.
func ScopePath(scope string) string {
	hash := sha256.Sum256([]byte(scope))
	return "xt-" + hex.EncodeToString(hash[:16])
}

func scopedShortcutName(scope, storageName string, place Place) string {
	storage := shortenedName(storageName, "储存端", 28)
	share := shortenedName(place.Name, "共享", 36)
	hash := sha256.Sum256([]byte(scope + "\x00" + place.ID))
	return ShortcutPrefix + storage + " - " + share + " (" + hex.EncodeToString(hash[:5]) + ")"
}

func shortenedName(name, fallback string, maxRunes int) string {
	name = sanitizeFile(name)
	if utf8.RuneCountInString(name) > maxRunes {
		name = strings.TrimRight(string([]rune(name)[:maxRunes]), " .")
	}
	if name == "" {
		return fallback
	}
	return name
}

// ShortcutName 网络位置文件夹名。
func ShortcutName(shareName string) string {
	return ShortcutPrefix + shortenedName(shareName, "共享", 80)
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

func shortcutPlaceholder(mark shortcutMarker) string {
	if mark.Scope == "" {
		return placeholderDir(mark.Name)
	}
	hash := sha256.Sum256([]byte(mark.ID))
	return filepath.Join(PlacesDir(), ScopePath(mark.Scope), hex.EncodeToString(hash[:16]))
}

func readMarker(path string) (shortcutMarker, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return shortcutMarker{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return shortcutMarker{}, false
	}
	var mark shortcutMarker
	if json.Unmarshal(b, &mark) == nil && mark.Scope != "" {
		return mark, mark.ID != "" && mark.Name != ""
	}
	mark = shortcutMarker{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "id="); ok {
			mark.ID = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "name="); ok {
			mark.Name = strings.TrimSpace(v)
		}
	}
	return mark, mark.ID != "" && mark.Name != ""
}

func writeMarker(path string, mark shortcutMarker) error {
	var b []byte
	if mark.Scope == "" {
		b = []byte("id=" + mark.ID + "\nname=" + mark.Name + "\n")
	} else {
		var err error
		b, err = json.Marshal(mark)
		if err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".xt-mark-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(b)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func ownsShortcut(dir string, want shortcutMarker) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	mark, ok := readMarker(filepath.Join(dir, MarkerName))
	return ok && mark.Scope == want.Scope && mark.ID == want.ID
}

// selectShortcutDir preserves any directory belonging to another scope or to the user.
func selectShortcutDir(root, base string, mark shortcutMarker) (string, bool, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", false, err
	}
	// Reuse a previously allocated collision suffix even if it is now possible
	// to create the unsuffixed name. The link only moves when its name changes.
	for _, entry := range entries {
		if shortcutCandidate(entry.Name(), base) {
			dir := filepath.Join(root, entry.Name())
			if ownsShortcut(dir, mark) {
				return dir, true, nil
			}
		}
	}
	for choice := 1; ; choice++ {
		name := base
		if choice > 1 {
			name += fmt.Sprintf(" (%d)", choice)
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), name) {
				name = entry.Name()
				break
			}
		}
		dir := filepath.Join(root, name)
		_, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return dir, false, nil
		}
		if err != nil {
			return "", false, err
		}
		if ownsShortcut(dir, mark) {
			return dir, true, nil
		}
	}
}

func shortcutCandidate(name, base string) bool {
	if strings.EqualFold(name, base) {
		return true
	}
	idx := strings.LastIndex(name, " (")
	if idx < 0 || !strings.HasSuffix(name, ")") || !strings.EqualFold(name[:idx], base) {
		return false
	}
	n, err := strconv.Atoi(name[idx+2 : len(name)-1])
	return err == nil && n >= 2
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

func scopedLiveUNC(port int, scope, shareName string) string {
	name := strings.TrimSpace(shareName)
	if scope == "" || name == "" || port <= 0 {
		return ""
	}
	return LiveUNC(port, ScopePath(scope)+`\`+name)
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
