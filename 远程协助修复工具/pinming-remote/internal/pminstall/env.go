package pminstall

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Env 可注入的检测环境。生产用默认 OS 实现；单测替换 Stat / VolumeOK 等。
type Env struct {
	Options
	Stat           func(string) (os.FileInfo, error)
	ReadFile       func(string) ([]byte, error)
	ReadDir        func(string) ([]os.DirEntry, error)
	VolumeOK       func(string) bool
	FileVersion    func(string) string
	RunningImages  func() []string
	Uninstall      func() []UninstallEntry
	Drives         func() []string
	ShortcutDirs   func() []string
	ShortcutTarget func(string) (string, error)
	Glob           func(string) ([]string, error)
}

func (e *Env) initDefaults() {
	if e.Now.IsZero() {
		e.Now = time.Now()
	}
	if e.ScanTimeout <= 0 {
		e.ScanTimeout = 12 * time.Second
	}
	if e.Stat == nil {
		e.Stat = os.Stat
	}
	if e.ReadFile == nil {
		e.ReadFile = os.ReadFile
	}
	if e.ReadDir == nil {
		e.ReadDir = os.ReadDir
	}
	if e.VolumeOK == nil {
		e.VolumeOK = defaultVolumeOK
	}
	if e.FileVersion == nil {
		e.FileVersion = fileVersion
	}
	if e.RunningImages == nil {
		e.RunningImages = listProcessImages
	}
	if e.Uninstall == nil {
		e.Uninstall = listUninstall
	}
	if e.Drives == nil {
		e.Drives = logicalDrives
	}
	if e.ShortcutDirs == nil {
		e.ShortcutDirs = shortcutDirs
	}
	if e.ShortcutTarget == nil {
		e.ShortcutTarget = parseLnkFile
	}
	if e.Glob == nil {
		e.Glob = filepath.Glob
	}
}

func (e *Env) fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := e.Stat(p)
	return err == nil && !st.IsDir()
}

func (e *Env) dirExists(p string) bool {
	st, err := e.Stat(p)
	return err == nil && st.IsDir()
}

// FindBox 只定位 PMBox.exe，不做目录扫描。
func FindBox(hint string) string {
	e := Env{Options: Options{Hint: hint}}
	e.initDefaults()
	return e.locateBox()
}

// Inspect 检测本机品茗已安装程序。ctx 主要用于取消目录扫描。
func Inspect(ctx context.Context, opts Options) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	e := Env{Options: opts}
	e.initDefaults()
	return e.run(ctx)
}
