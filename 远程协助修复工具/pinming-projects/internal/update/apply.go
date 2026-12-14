package update

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DetectEdition 安装版同目录有 Inno 的 unins000.exe，否则按绿色版。
func DetectEdition() string {
	exe, err := os.Executable()
	if err == nil {
		if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "unins000.exe")); err == nil {
			return EditionSetup
		}
	}
	return EditionPortable
}

// ApplyPortable 用 newPath 覆盖当前 exe：运行中的 exe 改名为 .old，新文件顶上原路径。
// Windows 允许重命名正在运行的 exe。调用方负责随后 RestartSelf 并退出。
func ApplyPortable(newPath string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前程序失败: %w", err)
	}
	if err := applyPortableAt(exe, newPath); err != nil {
		return exe, err
	}
	return exe, nil
}

// applyPortableAt 把 newPath 挪到 exe 路径，原 exe 改成 .old。便于单测。
func applyPortableAt(exe, newPath string) error {
	if strings.EqualFold(newPath, exe) {
		return fmt.Errorf("更新包文件名与当前程序冲突，请手动到面板下载")
	}
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(newPath)
		return fmt.Errorf("替换失败（无法重命名当前程序）: %w", err)
	}
	if err := os.Rename(newPath, exe); err != nil {
		_ = os.Rename(old, exe)
		return fmt.Errorf("替换失败（无法写入新程序）: %w", err)
	}
	return nil
}

// RollbackPortable 绿色版替换失败时把 .old 挪回去。
func RollbackPortable(exe string) error {
	old := exe + ".old"
	if _, err := os.Stat(old); err != nil {
		return err
	}
	os.Remove(exe)
	return os.Rename(old, exe)
}

// Wails 单实例互斥体名：wails-app-<UniqueId>sim。
const (
	MutexClient  = "wails-app-XT-PinmingProjects-Clientsim"
	MutexStorage = "wails-app-XT-PinmingProjects-StorageUIsim"
	MutexPrinter = "wails-app-XT-RemotePrint-UIsim"
)

var logf func(string)

// SetLogger 设置重启/清理日志回调，避免本包依赖 winui。
func SetLogger(fn func(string)) {
	logf = fn
}

func logMsg(msg string) {
	if logf != nil && msg != "" {
		logf(msg)
	}
}

// CleanupOldExe 启动时清掉绿色版自替换留下的 .old / .reopen。
// 旧进程或资源管理器可能还占着文件，所以会再试几次。
func CleanupOldExe() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cleanupOldExeAt(exe)
	go func() {
		for _, d := range []time.Duration{2 * time.Second, 6 * time.Second, 15 * time.Second, 40 * time.Second} {
			time.Sleep(d)
			cleanupOldExeAt(exe)
		}
	}()
}

func cleanupOldExeAt(exe string) {
	dir := filepath.Dir(exe)
	removed := false
	if err := os.Remove(exe + ".old"); err == nil {
		removed = true
	}
	if err := os.Remove(ReopenMarkPath(exe)); err == nil {
		removed = true
	}
	for _, pat := range []string{"*项目管理*.exe.old", "PinmingProjects*.exe.old"} {
		matches, _ := filepath.Glob(filepath.Join(dir, pat))
		for _, m := range matches {
			if err := os.Remove(m); err == nil {
				removed = true
			}
		}
	}
	// .noreopen 要等 .old 清掉后再删，否则 .old 兜底规则会在半夜把界面弹出来
	if !HasRecentOldExe(dir, 30*time.Minute) {
		_ = os.Remove(exe + ".noreopen")
	}
	if removed {
		logMsg("已清理绿色版更新残留")
	}
}

// ReopenMarkPath 更新后请再开一次界面的标记文件。
func ReopenMarkPath(exe string) string {
	return exe + ".reopen"
}

// WriteReopenMark 记下更新后需要重新打开界面。
func WriteReopenMark(exe string) error {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return fmt.Errorf("程序路径为空")
	}
	if err := os.WriteFile(ReopenMarkPath(exe), []byte("1"), 0o600); err != nil {
		return err
	}
	logMsg("已写下 reopen 标记")
	return nil
}

// HasReopenMark 是否还有「请再开界面」标记。
func HasReopenMark(exe string) bool {
	_, err := os.Stat(ReopenMarkPath(exe))
	return err == nil
}

// ClearReopenMark 去掉「请再开界面」标记。
func ClearReopenMark(exe string) {
	_ = os.Remove(ReopenMarkPath(exe))
}

// HasRecentOldExe 同目录是否有不久前留下的绿色版 .old。
func HasRecentOldExe(dir string, maxAge time.Duration) bool {
	if maxAge <= 0 {
		maxAge = 30 * time.Minute
	}
	cutoff := time.Now().Add(-maxAge)
	matches, _ := filepath.Glob(filepath.Join(dir, "*.exe.old"))
	for _, m := range matches {
		fi, err := os.Stat(m)
		if err == nil && !fi.IsDir() && fi.ModTime().After(cutoff) {
			return true
		}
	}
	return false
}

// ShouldReopenUI 更新刚完成、界面还没起来时为 true。
func ShouldReopenUI(exe string) bool {
	// 服务半夜自动更新时界面本来没开：不要因为留下了 .old 就把界面弹出来
	if _, err := os.Stat(exe + ".noreopen"); err == nil {
		if !HasReopenMark(exe) {
			return false
		}
	}
	if HasReopenMark(exe) {
		return true
	}
	return HasRecentOldExe(filepath.Dir(exe), 30*time.Minute)
}

// ForceExitAfter 更新后若正常退出卡住，到期强退，避免单实例锁一直占着。
func ForceExitAfter(d time.Duration) {
	if d <= 0 {
		d = 15 * time.Second
	}
	logMsg(fmt.Sprintf("若 %s 内未退出将强退", d))
	go func() {
		time.Sleep(d)
		logMsg("退出超时，强退")
		os.Exit(0)
	}()
}
