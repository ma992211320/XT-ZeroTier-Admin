package lockhost

import (
	"path/filepath"
	"regexp"
	"strings"

	"pinming-remote/internal/gbk"
)

var iniKV = regexp.MustCompile(`^\s*(\d+)\s*=\s*(.+)$`)

// SoftIDMapFromIni 解析锁主机 ServerConfig.ini 的 [SoftId] 段。
func SoftIDMapFromIni(installDir string) map[string]string {
	m := map[string]string{}
	text, err := gbk.ReadFile(filepath.Join(installDir, "ServerConfig.ini"))
	if err != nil {
		return m
	}
	in := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "[SoftId]") {
			in = true
			continue
		}
		if strings.HasPrefix(line, "[") {
			in = false
			continue
		}
		if in {
			if mm := iniKV.FindStringSubmatch(line); mm != nil {
				m[mm[1]] = strings.TrimSpace(mm[2])
			}
		}
	}
	return m
}
