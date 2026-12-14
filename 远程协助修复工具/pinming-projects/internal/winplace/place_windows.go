//go:build windows

package winplace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"pinming-projects/internal/winsys"
)

var opMu sync.Mutex

type placeState struct {
	Mode string `json:"mode"` // parked / live
	Port int    `json:"port"`
}

func loadState() placeState {
	var st placeState
	b, err := os.ReadFile(statePath())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(b, &st)
	return st
}

func saveState(st placeState) {
	_ = os.MkdirAll(filepath.Dir(statePath()), 0o700)
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = os.WriteFile(statePath(), b, 0o600)
}

// ParkAll 把已有 XT 入口改回占位目录。启动和退出时调用。
func ParkAll(exePath string) error {
	opMu.Lock()
	defer opMu.Unlock()
	parkLegacy := loadState().Mode != "parked"
	err := parkShortcuts(exePath, func(it marked) bool {
		return it.Scope == "" && parkLegacy || it.Scope != "" && it.Live
	})
	if err == nil && parkLegacy {
		saveState(placeState{Mode: "parked"})
	}
	return err
}

// ParkScoped leaves one storage's shortcuts in place and points them to the local placeholders.
func ParkScoped(scope, exePath string) error {
	if strings.TrimSpace(scope) == "" {
		return fmt.Errorf("缺少储存端标识")
	}
	opMu.Lock()
	defer opMu.Unlock()
	return parkShortcuts(exePath, func(it marked) bool { return it.Scope == scope && it.Live })
}

func parkShortcuts(exePath string, match func(marked) bool) error {
	list, err := listMarked()
	if err != nil {
		return err
	}
	changed := false
	var errs []error
	for _, it := range list {
		if !match(it) || !ownsShortcut(it.dir, it.shortcutMarker) {
			continue
		}
		target := shortcutPlaceholder(it.shortcutMarker)
		if err := writePlaceholder(target, exePath); err != nil {
			errs = append(errs, err)
			continue
		}
		it.Live = false
		if err := writeFolderShortcut(it.dir, it.shortcutMarker, target); err != nil {
			errs = append(errs, err)
			continue
		}
		changed = true
	}
	if changed {
		notifyShell()
	}
	return errors.Join(errs...)
}

// Sync 按当前共享列表创建/更新入口。port>0 时指向本机 WebDAV UNC。
func Sync(shares []Place, port int, exePath string) error {
	opMu.Lock()
	defer opMu.Unlock()
	if err := syncShortcuts("", "", shares, port, exePath); err != nil {
		return err
	}
	saveState(placeState{Mode: "live", Port: port})
	return nil
}

// SyncScoped creates, updates, and prunes shortcuts belonging to one storage only.
func SyncScoped(scope, storageName string, shares []Place, port int, exePath string) error {
	if strings.TrimSpace(scope) == "" {
		return fmt.Errorf("缺少储存端标识")
	}
	opMu.Lock()
	defer opMu.Unlock()
	return syncShortcuts(scope, storageName, shares, port, exePath)
}

func syncShortcuts(scope, storageName string, shares []Place, port int, exePath string) error {
	existing, err := listMarked()
	if err != nil {
		return err
	}
	if len(shares) != 0 && port > 0 {
		_ = EnsureWebClient()
	}
	wanted := make(map[string]bool, len(shares))
	written := make(map[string]bool, len(shares))
	for _, sh := range shares {
		if strings.TrimSpace(sh.Name) == "" || sh.ID == "" || wanted[sh.ID] {
			continue
		}
		wanted[sh.ID] = true
		mark := shortcutMarker{ID: sh.ID, Name: sh.Name, Scope: scope, Live: port > 0}
		target := shortcutPlaceholder(mark)
		if err := writePlaceholder(target, exePath); err != nil {
			return err
		}
		name := ShortcutName(sh.Name)
		if scope != "" {
			name = scopedShortcutName(scope, storageName, sh)
		}
		if port > 0 {
			target = LiveUNC(port, sh.Name)
			if scope != "" {
				target = scopedLiveUNC(port, scope, sh.Name)
			}
		}
		dir, err := syncFolderShortcut(name, mark, target)
		if err != nil {
			return err
		}
		written[dir] = true
	}
	removed, err := removeShortcuts(existing, func(it marked) bool { return it.Scope == scope && !written[it.dir] })
	if removed || len(written) != 0 {
		notifyShell()
	}
	return err
}

// RemoveOurs 用户关掉「在此电脑显示」时删掉我们建的入口。
func RemoveOurs() error {
	opMu.Lock()
	defer opMu.Unlock()
	list, err := listMarked()
	if err != nil {
		return err
	}
	changed, err := removeShortcuts(list, func(marked) bool { return true })
	if err == nil {
		saveState(placeState{Mode: "parked"})
	}
	if changed {
		notifyShell()
	}
	return err
}

// RemoveScoped removes only shortcuts for the indicated storage.
func RemoveScoped(scope string) error {
	if strings.TrimSpace(scope) == "" {
		return fmt.Errorf("缺少储存端标识")
	}
	return removeScope(scope)
}

// RemoveLegacy removes only pre-multi-storage shortcuts after migration has succeeded.
func RemoveLegacy() error {
	return removeScope("")
}

func removeScope(scope string) error {
	opMu.Lock()
	defer opMu.Unlock()
	list, err := listMarked()
	if err != nil {
		return err
	}
	changed, err := removeShortcuts(list, func(it marked) bool { return it.Scope == scope })
	if changed {
		notifyShell()
	}
	return err
}

func removeShortcuts(list []marked, match func(marked) bool) (bool, error) {
	changed := false
	var errs []error
	for _, it := range list {
		if !match(it) || !ownsShortcut(it.dir, it.shortcutMarker) {
			continue
		}
		if err := os.RemoveAll(it.dir); err != nil {
			errs = append(errs, err)
		} else {
			changed = true
		}
	}
	return changed, errors.Join(errs...)
}

// OpenThisPC 打开「此电脑」。
func OpenThisPC() error {
	cmd := exec.Command("explorer.exe", "shell:MyComputerFolder")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("打不开此电脑: %w", err)
	}
	return nil
}

// EnsureWebClient 尽量拉起 WebClient 服务（Windows WebDAV 依赖它）。
func EnsureWebClient() error {
	out, err := winsys.RunHidden(8*time.Second, "sc", "start", "WebClient")
	if err == nil {
		return nil
	}
	// 1056 = 服务已在跑
	if strings.Contains(out, "1056") || strings.Contains(err.Error(), "1056") {
		return nil
	}
	return err
}

// RaiseSizeLimit 尝试把 WebDAV 单文件上限调到约 4GB。需要管理员。
func RaiseSizeLimit() error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\WebClient\Parameters`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue("FileSizeLimitInBytes", 0xffffffff)
}

type marked struct {
	shortcutMarker
	dir string
}

func listMarked() ([]marked, error) {
	root := networkShortcutsDir()
	if root == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []marked
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		mark, ok := readMarker(filepath.Join(dir, MarkerName))
		if !ok {
			continue
		}
		out = append(out, marked{shortcutMarker: mark, dir: dir})
	}
	return out, nil
}

func writePlaceholder(dir, exePath string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	txt := "\uFEFF请先打开「XT项目管理」用户端。\r\n\r\n" +
		"用户端打开并连上储存端之后，再点「此电脑」里的这个位置，" +
		"就能像普通文件夹一样打开、复制、粘贴文件。\r\n\r\n" +
		"也可以双击「打开用户端」。\r\n"
	if err := os.WriteFile(filepath.Join(dir, "请先打开用户端.txt"), []byte(txt), 0o644); err != nil {
		return err
	}
	if strings.TrimSpace(exePath) != "" {
		if err := writeShortcut(filepath.Join(dir, "打开用户端.lnk"), exePath); err != nil {
			return err
		}
	}
	return nil
}

func syncFolderShortcut(name string, mark shortcutMarker, target string) (string, error) {
	root := networkShortcutsDir()
	if root == "" {
		return "", fmt.Errorf("找不到网络位置目录")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	dir, owned, err := selectShortcutDir(root, name, mark)
	if err != nil {
		return "", err
	}
	if owned {
		return dir, writeFolderShortcut(dir, mark, target)
	}
	staged, err := os.MkdirTemp(root, ".xt-place-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staged)
	if err := writeFolderShortcut(staged, mark, target); err != nil {
		return "", err
	}
	if _, err := os.Lstat(dir); err == nil {
		return "", fmt.Errorf("网络位置已被占用：%s", filepath.Base(dir))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(staged, dir); err != nil {
		return "", err
	}
	return dir, nil
}

func writeFolderShortcut(dir string, mark shortcutMarker, target string) error {
	ini := "[.ShellClassInfo]\r\nCLSID2={0AFACED1-E828-11D1-9187-B532F1E9575D}\r\nFlags=2\r\n"
	iniPath := filepath.Join(dir, "desktop.ini")
	_ = windows.SetFileAttributes(wide(iniPath), windows.FILE_ATTRIBUTE_NORMAL)
	if err := os.WriteFile(iniPath, []byte(ini), 0o644); err != nil {
		return err
	}
	markerPath := filepath.Join(dir, MarkerName)
	_ = windows.SetFileAttributes(wide(markerPath), windows.FILE_ATTRIBUTE_NORMAL)
	defer windows.SetFileAttributes(wide(markerPath), windows.FILE_ATTRIBUTE_HIDDEN)
	markingLive := mark.Scope != "" && mark.Live
	// Mark live shortcuts before exposing a live link. Leave the live marker
	// intact when parking until the link has successfully been redirected.
	if markingLive {
		if err := writeMarker(markerPath, mark); err != nil {
			return err
		}
	}
	if err := writeShortcut(filepath.Join(dir, "target.lnk"), target); err != nil {
		return err
	}
	if !markingLive {
		if err := writeMarker(markerPath, mark); err != nil {
			return err
		}
	}
	_ = windows.SetFileAttributes(wide(iniPath), windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM)
	_ = windows.SetFileAttributes(wide(dir), windows.FILE_ATTRIBUTE_SYSTEM)
	return nil
}

func writeShortcut(lnkPath, target string) error {
	script := fmt.Sprintf(
		"$s=(New-Object -ComObject WScript.Shell).CreateShortcut(%s); $s.TargetPath=%s; $s.Save()",
		psQuote(lnkPath), psQuote(target))
	_, err := winsys.RunPowerShell(20*time.Second, script)
	if err != nil {
		return fmt.Errorf("写快捷方式失败: %w", err)
	}
	return nil
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func wide(path string) *uint16 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	return p
}

var (
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify = shell32.NewProc("SHChangeNotify")
)

func notifyShell() {
	root := networkShortcutsDir()
	if root == "" {
		return
	}
	const shcneUpdateDir = 0x00001000
	const shcnfPathW = 0x0005
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return
	}
	_, _, _ = procSHChangeNotify.Call(shcneUpdateDir, shcnfPathW, uintptr(unsafe.Pointer(p)), 0)
}
