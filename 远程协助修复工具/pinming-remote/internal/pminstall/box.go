package pminstall

import (
	"path/filepath"
	"strings"
)

func (e *Env) locateBox() string {
	for _, img := range e.RunningImages() {
		if strings.EqualFold(baseOf(img), "PMBox.exe") && e.fileExists(img) {
			return img
		}
	}
	if p := e.boxFromUninstall(); p != "" {
		return p
	}
	if p := e.boxFromGlobs(); p != "" {
		return p
	}
	return e.resolvePMBox(e.Hint)
}

func (e *Env) resolvePMBox(hint string) string {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return ""
	}
	if strings.EqualFold(baseOf(hint), "PMBox.exe") && e.fileExists(hint) {
		return hint
	}
	if e.dirExists(hint) {
		p := joinInstall(hint, "PMBox.exe")
		if e.fileExists(p) {
			return p
		}
	}
	// 允许传入 soft_dic.cache 或 datas 目录
	if strings.EqualFold(baseOf(hint), "soft_dic.cache") {
		box := joinInstall(dirOf(dirOf(hint)), "PMBox.exe")
		if e.fileExists(box) {
			return box
		}
	}
	if strings.EqualFold(baseOf(hint), "datas") {
		box := joinInstall(dirOf(hint), "PMBox.exe")
		if e.fileExists(box) {
			return box
		}
	}
	return ""
}

func (e *Env) boxFromUninstall() string {
	for _, u := range e.Uninstall() {
		nameOK := strings.Contains(u.Name, "品茗盒子") || strings.Contains(strings.ToLower(u.Name), "pinmingbox")
		loc := slashNorm(u.Location)
		locOK := strings.Contains(strings.ToLower(loc), `\pinming\pmss\`) ||
			strings.HasSuffix(strings.ToLower(loc), `\pinming\pmss`)
		if !nameOK && !locOK {
			continue
		}
		if p := e.findPMBoxNear(u.Location); p != "" {
			return p
		}
	}
	return ""
}

func (e *Env) findPMBoxNear(loc string) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return ""
	}
	if strings.EqualFold(baseOf(loc), "PMBox.exe") && e.fileExists(loc) {
		return loc
	}
	cands := []string{
		joinInstall(loc, "PMBox.exe"),
		joinInstall(dirOf(loc), "PMBox.exe"),
	}
	for _, p := range cands {
		if e.fileExists(p) {
			return p
		}
	}
	matches, _ := e.Glob(filepath.Join(loc, "*", "PMBox.exe"))
	for _, m := range matches {
		if e.fileExists(m) {
			return m
		}
	}
	return ""
}

func (e *Env) boxFromGlobs() string {
	var best string
	var bestMod int64
	for _, g := range e.boxGlobPatterns() {
		matches, _ := e.Glob(g)
		for _, m := range matches {
			if !e.fileExists(m) {
				continue
			}
			st, err := e.Stat(m)
			if err != nil {
				continue
			}
			if t := st.ModTime().Unix(); t >= bestMod {
				best, bestMod = m, t
			}
		}
	}
	return best
}

func (e *Env) boxGlobPatterns() []string {
	rels := [][]string{
		{"PinMing", "PMSS", "品茗盒子+", "PMBox.exe"},
		{"PinMing", "PMSS", "*", "PMBox.exe"},
		{"PinMing", "PMSS", "PMBox.exe"},
		{"Program Files", "PinMing", "PMSS", "*", "PMBox.exe"},
		{"Program Files (x86)", "PinMing", "PMSS", "*", "PMBox.exe"},
		{"品茗软件", "PMSS", "*", "PMBox.exe"},
		{"品茗软件", "*", "PMBox.exe"},
	}
	var out []string
	for _, d := range e.Drives() {
		for _, rel := range rels {
			parts := append([]string{d}, rel...)
			out = append(out, filepath.Join(parts...))
		}
	}
	return out
}

func (e *Env) cachePathOf(boxExe string) string {
	if boxExe == "" {
		return ""
	}
	if looksWindowsPath(slashNorm(boxExe)) {
		return joinInstall(joinInstall(dirOf(boxExe), "datas"), "soft_dic.cache")
	}
	return filepath.Join(filepath.Dir(boxExe), "datas", "soft_dic.cache")
}

func (e *Env) locatePmNet(boxExe string) string {
	for _, img := range e.RunningImages() {
		if strings.EqualFold(baseOf(img), "PmNet.exe") && !isExcludedPath(img) && e.fileExists(img) {
			return img
		}
	}
	if boxExe != "" {
		p := joinInstall(dirOf(boxExe), "PmNet.exe")
		if e.fileExists(p) {
			return p
		}
	}
	var best string
	var bestMod int64
	rels := [][]string{
		{"PinMing", "PMSS", "PmNet.exe"},
		{"PinMing", "PMSS", "*", "PmNet.exe"},
		{"Program Files", "PinMing", "PMSS", "*", "PmNet.exe"},
		{"Program Files (x86)", "PinMing", "PMSS", "*", "PmNet.exe"},
		{"品茗软件", "PMSS", "*", "PmNet.exe"},
	}
	for _, d := range e.Drives() {
		for _, rel := range rels {
			matches, _ := e.Glob(filepath.Join(append([]string{d}, rel...)...))
			for _, m := range matches {
				if isExcludedPath(m) || !e.fileExists(m) {
					continue
				}
				st, err := e.Stat(m)
				if err != nil {
					continue
				}
				if t := st.ModTime().Unix(); t >= bestMod {
					best, bestMod = m, t
				}
			}
		}
	}
	return best
}
