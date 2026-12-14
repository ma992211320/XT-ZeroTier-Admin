package placefs

import "strings"

// IsJunk 资源管理器 / Office 会往目录里塞的临时文件，不进储存端。
func IsJunk(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return true
	}
	lower := strings.ToLower(n)
	switch lower {
	case "desktop.ini", "thumbs.db", "ehthumbs.db", ".ds_store",
		"folder.jpg", "folder.gif", "autorun.inf":
		return true
	}
	if strings.HasPrefix(n, "~$") || strings.HasPrefix(n, ".~") {
		return true
	}
	if strings.HasSuffix(lower, ":zone.identifier") {
		return true
	}
	return false
}
