package prodlock

import (
	"strconv"
	"strings"

	"pinming-remote/internal/inidoc"
)

// RockeyFields rockeyInfo.ini 里与锁客户端相关的键。
type RockeyFields struct {
	SoftID     int
	AreaID     string
	RockeyInfo string
	RunMode    string
}

// parseRockey 宽松读取：不依赖节名，取文件里最后一次出现的键。
func parseRockey(raw []byte) RockeyFields {
	keys := looseKeys(raw)
	var f RockeyFields
	f.SoftID = atoi(firstNonEmpty(keys["softid"], keys["soft_id"]))
	f.AreaID = firstNonEmpty(keys["areaid"], keys["area_id"])
	f.RockeyInfo = keys["rockeyinfo"]
	f.RunMode = keys["runmode"]
	return f
}

func loadRockey(path string) RockeyFields {
	if path == "" || !fileExists(path) {
		return RockeyFields{}
	}
	doc, err := inidoc.Load(path)
	if err != nil {
		return RockeyFields{}
	}
	b, err := doc.Bytes()
	if err != nil {
		return RockeyFields{}
	}
	return parseRockey(b)
}

func looseKeys(raw []byte) map[string]string {
	doc := inidoc.Parse(raw)
	b, err := doc.Bytes()
	if err != nil {
		b = raw
	}
	m := map[string]string{}
	for _, ln := range strings.Split(string(b), "\n") {
		s := strings.TrimSpace(strings.TrimSuffix(ln, "\r"))
		if s == "" || s[0] == ';' || s[0] == '#' || s[0] == '[' {
			continue
		}
		i := strings.IndexByte(s, '=')
		if i <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(s[:i]))
		v := strings.TrimSpace(s[i+1:])
		m[k] = v
	}
	return m
}

func atoi(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
