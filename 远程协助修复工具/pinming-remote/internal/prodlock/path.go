package prodlock

import (
	"os"
	"path/filepath"
	"strings"
)

func trim(s string) string { return strings.TrimSpace(s) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func slashNorm(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "/", "\\")
	for strings.Contains(p, `\\`) {
		if strings.HasPrefix(p, `\\`) {
			rest := strings.ReplaceAll(p[2:], `\\`, `\`)
			p = `\\` + rest
			break
		}
		p = strings.ReplaceAll(p, `\\`, `\`)
	}
	return strings.TrimRight(p, `\`)
}

func looksWindowsPath(p string) bool {
	p = slashNorm(p)
	return len(p) >= 2 && p[1] == ':'
}

func dirOf(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	n := slashNorm(p)
	if looksWindowsPath(n) {
		if i := strings.LastIndex(n, `\`); i >= 0 {
			return n[:i]
		}
		return n
	}
	return filepath.Dir(filepath.FromSlash(strings.ReplaceAll(p, "\\", "/")))
}

func baseOf(p string) string {
	p = slashNorm(p)
	if i := strings.LastIndex(p, `\`); i >= 0 {
		return p[i+1:]
	}
	return filepath.Base(p)
}

func joinInstall(dir, name string) string {
	dir = strings.TrimSpace(dir)
	name = strings.TrimSpace(name)
	if dir == "" {
		return name
	}
	if name == "" {
		return slashNorm(dir)
	}
	d := slashNorm(dir)
	if looksWindowsPath(d) {
		return d + `\` + name
	}
	return filepath.Clean(filepath.Join(dir, name))
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func sameDir(a, b string) bool {
	return strings.EqualFold(slashNorm(dirOf(a)), slashNorm(dirOf(b)))
}

func normalizeKey(p string) string {
	return strings.ToUpper(slashNorm(p))
}

// isForbiddenConfig 禁止把 BIM/云 配置或 LockTool/RockTool 里那份当成业务锁配置。
func isForbiddenConfig(p string) bool {
	s := strings.ToLower(slashNorm(p))
	if s == "" {
		return true
	}
	if strings.HasSuffix(s, `\pmconfig.ini`) || strings.HasSuffix(s, `/pmconfig.ini`) {
		return true
	}
	if strings.Contains(s, `\tools\locktool\`) || strings.Contains(s, `\tools\rocktool\`) {
		return true
	}
	if strings.Contains(s, `/tools/locktool/`) || strings.Contains(s, `/tools/rocktool/`) {
		return true
	}
	base := strings.ToLower(baseOf(p))
	return base == "pmconfig.ini"
}

func isExcludedExe(p string) bool {
	b := strings.ToLower(baseOf(p))
	switch b {
	case "pmbox.exe", "pmnet.exe", "locktool.exe", "readlock.exe",
		strings.ToLower(ConfigToolName):
		return true
	}
	return false
}
