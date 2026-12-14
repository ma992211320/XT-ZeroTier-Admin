//go:build windows

package winplace

import (
	"encoding/json"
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
	if loadState().Mode == "parked" {
		return nil
	}
	list, err := listMarked()
	if err != nil {
		return err
	}
	for _, it := range list {
		if err := writePlaceholder(it.Name, exePath); err != nil {
			return err
		}
		if err := writeFolderShortcut(it.dir, it.Name, it.ID, placeholderDir(it.Name)); err != nil {
			return err
		}
	}
	saveState(placeState{Mode: "parked"})
	notifyShell()
	return nil
}

// Sync 按当前共享列表创建/更新入口。port>0 时指向本机 WebDAV UNC。
func Sync(shares []Place, port int, exePath string) error {
	opMu.Lock()
	defer opMu.Unlock()
	_ = EnsureWebClient()
	wanted := map[string]Place{}
	for _, sh := range shares {
		if strings.TrimSpace(sh.Name) == "" || sh.ID == "" {
			continue
		}
		wanted[sh.ID] = sh
		if err := writePlaceholder(sh.Name, exePath); err != nil {
			return err
		}
		dir := filepath.Join(networkShortcutsDir(), ShortcutName(sh.Name))
		target := placeholderDir(sh.Name)
		if port > 0 {
			target = LiveUNC(port, sh.Name)
		}
		if err := writeFolderShortcut(dir, sh.Name, sh.ID, target); err != nil {
			return err
		}
	}
	existing, err := listMarked()
	if err != nil {
		return err
	}
	for _, it := range existing {
		if _, ok := wanted[it.ID]; ok {
			continue
		}
		_ = os.RemoveAll(it.dir)
	}
	saveState(placeState{Mode: "live", Port: port})
	notifyShell()
	return nil
}

// RemoveOurs 用户关掉「在此电脑显示」时删掉我们建的入口。
func RemoveOurs() error {
	opMu.Lock()
	defer opMu.Unlock()
	list, err := listMarked()
	if err != nil {
		return err
	}
	if len(list) == 0 && loadState().Mode == "parked" {
		return nil
	}
	for _, it := range list {
		_ = os.RemoveAll(it.dir)
	}
	saveState(placeState{Mode: "parked"})
	if len(list) == 0 {
		return nil
	}
	notifyShell()
	return nil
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
	ID   string
	Name string
	dir  string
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
		id, name, ok := readMarker(filepath.Join(dir, MarkerName))
		if !ok {
			continue
		}
		out = append(out, marked{ID: id, Name: name, dir: dir})
	}
	return out, nil
}

func readMarker(path string) (id, name string, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if v, found := strings.CutPrefix(line, "id="); found {
			id = strings.TrimSpace(v)
		}
		if v, found := strings.CutPrefix(line, "name="); found {
			name = strings.TrimSpace(v)
		}
	}
	return id, name, id != "" && name != ""
}

func writePlaceholder(shareName, exePath string) error {
	dir := placeholderDir(shareName)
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

func writeFolderShortcut(dir, shareName, shareID, target string) error {
	root := networkShortcutsDir()
	if root == "" {
		return fmt.Errorf("找不到网络位置目录")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ini := "[.ShellClassInfo]\r\nCLSID2={0AFACED1-E828-11D1-9187-B532F1E9575D}\r\nFlags=2\r\n"
	iniPath := filepath.Join(dir, "desktop.ini")
	_ = windows.SetFileAttributes(wide(iniPath), windows.FILE_ATTRIBUTE_NORMAL)
	if err := os.WriteFile(iniPath, []byte(ini), 0o644); err != nil {
		return err
	}
	if err := writeShortcut(filepath.Join(dir, "target.lnk"), target); err != nil {
		return err
	}
	mark := "id=" + shareID + "\nname=" + shareName + "\n"
	if err := os.WriteFile(filepath.Join(dir, MarkerName), []byte(mark), 0o644); err != nil {
		return err
	}
	_ = windows.SetFileAttributes(wide(iniPath), windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM)
	_ = windows.SetFileAttributes(wide(filepath.Join(dir, MarkerName)), windows.FILE_ATTRIBUTE_HIDDEN)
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
