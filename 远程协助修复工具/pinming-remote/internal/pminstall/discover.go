package pminstall

import (
	"path/filepath"
	"strings"
)

func isPinmingUninstall(u UninstallEntry) bool {
	if containsPinming(u.Name) || containsPinming(u.Publisher) {
		return true
	}
	loc := strings.ToLower(slashNorm(u.Location))
	if strings.Contains(loc, "pinming") || strings.Contains(loc, "pmss") || strings.Contains(u.Location, "品茗") {
		return true
	}
	icon := stripIconIndex(u.DisplayIcon)
	return isKnownBusiness(baseOf(icon))
}

func (e *Env) discoverUninstall() []foundExe {
	var out []foundExe
	for _, u := range e.Uninstall() {
		if !isPinmingUninstall(u) {
			continue
		}
		p, ok := e.exeFromUninstall(u)
		if !ok {
			continue
		}
		if isExcludedName(baseOf(p)) || isExcludedPath(p) {
			continue
		}
		out = append(out, foundExe{
			Path:    p,
			Name:    strings.TrimSpace(u.Name),
			Version: strings.TrimSpace(u.Version),
			Source:  "卸载注册表",
			Exists:  true,
		})
	}
	return out
}

func (e *Env) exeFromUninstall(u UninstallEntry) (string, bool) {
	icon := stripIconIndex(u.DisplayIcon)
	if icon != "" && isKnownBusiness(baseOf(icon)) && !isExcludedName(baseOf(icon)) && e.fileExists(icon) {
		return icon, true
	}
	loc := strings.TrimSpace(u.Location)
	if loc == "" {
		return "", false
	}
	for _, name := range knownBusinessList {
		p := joinInstall(loc, name)
		if e.fileExists(p) {
			return p, true
		}
		matches, _ := e.Glob(filepath.Join(loc, "*", name))
		for _, m := range matches {
			if e.fileExists(m) && !isExcludedPath(m) {
				return m, true
			}
		}
	}
	return "", false
}

func (e *Env) discoverProcesses() []foundExe {
	var out []foundExe
	seen := map[string]bool{}
	for _, img := range e.RunningImages() {
		if !isKnownBusiness(baseOf(img)) || isExcludedName(baseOf(img)) || isExcludedPath(img) {
			continue
		}
		if !e.fileExists(img) {
			continue
		}
		key := normalizePath(img)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, foundExe{
			Path:   img,
			Source: "运行中进程",
			Exists: true,
		})
	}
	return out
}

func (e *Env) discoverShortcuts() []foundExe {
	var out []foundExe
	seen := map[string]bool{}
	for _, dir := range e.ShortcutDirs() {
		e.walkShortcuts(dir, 0, &out, seen)
	}
	return out
}

func (e *Env) walkShortcuts(dir string, depth int, out *[]foundExe, seen map[string]bool) {
	if depth > 4 || shouldSkipDir(dir) {
		return
	}
	entries, err := e.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		name := ent.Name()
		p := filepath.Join(dir, name)
		if ent.IsDir() {
			if skipDirName(name) {
				continue
			}
			e.walkShortcuts(p, depth+1, out, seen)
			continue
		}
		if !strings.EqualFold(filepath.Ext(name), ".lnk") {
			continue
		}
		target, err := e.ShortcutTarget(p)
		if err != nil || target == "" {
			continue
		}
		if isExcludedName(baseOf(target)) || isExcludedPath(target) {
			continue
		}
		if !isKnownBusiness(baseOf(target)) && !containsPinming(target) {
			continue
		}
		key := normalizePath(target)
		if seen[key] {
			continue
		}
		seen[key] = true
		exists := e.fileExists(target)
		*out = append(*out, foundExe{
			Path:   target,
			Name:   strings.TrimSuffix(name, filepath.Ext(name)),
			Source: "快捷方式",
			Exists: exists,
		})
	}
}

func (e *Env) foundFromPath(p, source string) foundExe {
	p = strings.TrimSpace(p)
	return foundExe{
		Path:   p,
		Name:   strings.TrimSuffix(baseOf(p), filepath.Ext(baseOf(p))),
		Source: source,
		Exists: e.fileExists(p),
	}
}
