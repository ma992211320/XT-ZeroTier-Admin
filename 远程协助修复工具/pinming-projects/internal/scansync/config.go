package scansync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"pinming-projects/internal/store"
)

// Config binds a scan share to a local directory. A folder rule applies to all
// descendants unless a more specific folder or file rule overrides it.
type Config struct {
	LocalDir        string          `json:"localDir"`
	KeepDeleted     bool            `json:"keepDeleted"`
	Rules           map[string]bool `json:"rules"`
	FileRules       map[string]bool `json:"fileRules,omitempty"`
	normalizedRules bool
	ancestors       map[string]struct{}
}

func (c Config) Enabled(rel string) bool {
	folder := pathKey(rel)
	for {
		if enabled, ok := c.rule(c.Rules, folder); ok {
			return enabled
		}
		if folder == "" {
			return false
		}
		folder = parentPath(folder)
	}
}

// FileEnabled gives an explicit file rule priority over the containing folder.
func (c Config) FileEnabled(rel string) bool {
	if rel == "" {
		return false
	}
	if enabled, ok := c.rule(c.FileRules, pathKey(rel)); ok {
		return enabled
	}
	return c.Enabled(parentPath(rel))
}

func (c Config) ShouldVisit(rel string) bool {
	if c.Enabled(rel) {
		return true
	}
	if c.normalizedRules {
		_, ok := c.ancestors[pathKey(rel)]
		return ok
	}
	prefix := pathKey(rel) + "/"
	for _, rules := range []map[string]bool{c.Rules, c.FileRules} {
		for key, enabled := range rules {
			if enabled && (rel == "" || strings.HasPrefix(pathKey(key), prefix)) {
				return true
			}
		}
	}
	return false
}

func (c Config) rule(rules map[string]bool, path string) (bool, bool) {
	if enabled, ok := rules[path]; ok || c.normalizedRules {
		return enabled, ok
	}
	for key, enabled := range rules {
		if strings.EqualFold(key, path) {
			return enabled, true
		}
	}
	return false, false
}

// FolderPath checks the path before it is used in a rule or joined locally.
// The empty path represents the root of the share.
func FolderPath(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if rel == "" {
		return "", nil
	}
	for _, name := range strings.Split(rel, "/") {
		if !validName(name) {
			return "", fmt.Errorf("同步路径包含 Windows 不支持的名称：%s", rel)
		}
	}
	if _, err := filepath.Localize(rel); err != nil {
		return "", fmt.Errorf("无效的同步路径：%s", rel)
	}
	return rel, nil
}

func validName(name string) bool {
	clean, err := store.SanitizeName(name)
	if err != nil || clean != name || !utf8.ValidString(name) {
		return false
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM¹", "COM²", "COM³",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT¹", "LPT²", "LPT³":
		return false
	}
	return true
}

func parentPath(rel string) string {
	if index := strings.LastIndexByte(rel, '/'); index >= 0 {
		return rel[:index]
	}
	return ""
}

func pathKey(rel string) string {
	return strings.ToLower(rel)
}

// ValidateLocalDir returns the concrete existing directory chosen by the user.
// Synchronization never creates or chooses the target directory itself.
func ValidateLocalDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("请选择本机同步文件夹")
	}
	dir = filepath.Clean(dir)
	if err := validateLocalVolume(dir); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("无法访问本机同步文件夹：%w", err)
	}
	if err := validateLocalVolume(resolved); err != nil {
		return "", err
	}
	if filepath.Dir(resolved) == resolved {
		return "", fmt.Errorf("请选择磁盘下的一个文件夹作为同步位置")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("无法访问本机同步文件夹：%w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("本机同步位置必须是文件夹")
	}
	return resolved, nil
}

func (c Config) localDir() (string, error) {
	dir, err := ValidateLocalDir(c.LocalDir)
	if err != nil {
		return "", err
	}
	if !sameLocalPath(dir, filepath.Clean(c.LocalDir)) {
		return "", fmt.Errorf("本机同步文件夹的实际位置已变化，请重新选择")
	}
	return dir, nil
}

// LocalFolder resolves an enabled scan folder to its existing local copy.
func (c Config) LocalFolder(rel string) (string, error) {
	path, err := FolderPath(rel)
	if err != nil {
		return "", err
	}
	if !c.Enabled(path) {
		return "", fmt.Errorf("此文件夹未开启下载同步")
	}
	dir, err := c.localDir()
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("无法访问本机同步文件夹：%w", err)
	}
	defer root.Close()
	if err := ensureDirectory(root, path, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("本机还没有这个文件夹，请等待同步后再试")
		}
		return "", fmt.Errorf("无法打开对应的本机文件夹：%w", err)
	}
	return filepath.Join(dir, filepath.FromSlash(path)), nil
}

func (c Config) normalized() (Config, error) {
	var err error
	c.Rules, err = normalizeRules(c.Rules, true, "文件夹")
	if err != nil {
		return Config{}, err
	}
	c.FileRules, err = normalizeRules(c.FileRules, false, "文件")
	if err != nil {
		return Config{}, err
	}
	c.ancestors = make(map[string]struct{})
	for _, rules := range []map[string]bool{c.Rules, c.FileRules} {
		for p, enabled := range rules {
			if enabled {
				for p != "" {
					p = parentPath(p)
					if _, known := c.ancestors[p]; known {
						break
					}
					c.ancestors[p] = struct{}{}
				}
			}
		}
	}
	c.normalizedRules = true
	return c, nil
}

func normalizeRules(input map[string]bool, allowRoot bool, label string) (map[string]bool, error) {
	rules := make(map[string]bool, len(input))
	for raw, enabled := range input {
		path, err := FolderPath(raw)
		if err != nil || path != raw || (!allowRoot && path == "") {
			return nil, fmt.Errorf("无效的%s同步规则：%s", label, raw)
		}
		key := pathKey(path)
		if previous, ok := rules[key]; ok && previous != enabled {
			return nil, fmt.Errorf("%s同步规则冲突：%s", label, path)
		}
		rules[key] = enabled
	}
	return rules, nil
}

func sameLocalPath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
