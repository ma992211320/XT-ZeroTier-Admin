// Package wintray 给两端界面用：关闭行为偏好、登录自启、系统托盘。
// 不管储存端 Windows 服务，也不写 ProgramData 里的引导配置。
package wintray

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	KindClient  = "client"
	KindStorage = "storage"

	ActionAsk  = "ask"
	ActionTray = "tray"
	ActionQuit = "quit"
)

// Prefs 窗口关闭偏好，存用户目录，与账号、项目库无关。
type Prefs struct {
	CloseAction string `json:"closeAction"`
}

// View 给前端一次读完的窗口设置。
type View struct {
	CloseAction     string `json:"closeAction"`
	AutoStart       bool   `json:"autoStart"`
	AutoStartLocked bool   `json:"autoStartLocked"`
	AutoStartHint   string `json:"autoStartHint"`
}

var prefsPathFn = defaultPrefsPath

// NormalizeAction 只接受 ask / tray / quit，其余当作每次询问。
func NormalizeAction(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case ActionTray:
		return ActionTray
	case ActionQuit:
		return ActionQuit
	default:
		return ActionAsk
	}
}

// HasTrayFlag 启动参数是否要求先缩到托盘。
func HasTrayFlag(argv []string) bool {
	for _, a := range argv {
		if a == "-tray" || a == "--tray" {
			return true
		}
	}
	return false
}

// RunValueName 当前用户 Run 项的值名。
func RunValueName(kind string) string {
	if kind == KindStorage {
		return "PinmingProjectsStorageUI"
	}
	return "PinmingProjectsClient"
}

// Command 登录自启命令行。路径含空格时加引号；记住最小化则带 -tray。
func Command(exe string, tray bool) string {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return ""
	}
	cmd := `"` + exe + `"`
	if tray {
		return cmd + " -tray"
	}
	return cmd
}

func defaultPrefsPath(kind string) string {
	dir := os.Getenv("APPDATA")
	if dir == "" {
		dir = os.Getenv("LOCALAPPDATA")
	}
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "PinmingProjects")
	} else {
		dir = filepath.Join(dir, "PinmingProjects")
	}
	name := "ui-window.json"
	if kind == KindStorage {
		name = "ui-window-storage.json"
	}
	return filepath.Join(dir, name)
}

// PrefsPath 偏好文件路径（测试可替换）。
func PrefsPath(kind string) string {
	return prefsPathFn(kind)
}

// Load 读关闭行为；文件不存在或坏了就当作每次询问。
func Load(kind string) Prefs {
	b, err := os.ReadFile(PrefsPath(kind))
	if err != nil {
		return Prefs{CloseAction: ActionAsk}
	}
	var p Prefs
	if json.Unmarshal(b, &p) != nil {
		return Prefs{CloseAction: ActionAsk}
	}
	p.CloseAction = NormalizeAction(p.CloseAction)
	return p
}

// Save 写下关闭行为。
func Save(kind, action string) error {
	p := Prefs{CloseAction: NormalizeAction(action)}
	path := PrefsPath(kind)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
