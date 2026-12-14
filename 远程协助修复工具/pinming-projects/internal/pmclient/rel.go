package pmclient

import (
	"strings"
)

func joinRel(parts ...string) string {
	var segs []string
	for _, p := range parts {
		p = strings.ReplaceAll(p, `\`, "/")
		for _, s := range strings.Split(p, "/") {
			s = strings.TrimSpace(s)
			if s == "" || s == "." || s == ".." {
				continue
			}
			segs = append(segs, s)
		}
	}
	return strings.Join(segs, "/")
}

func splitRelSegs(rel string) []string {
	rel = strings.Trim(strings.ReplaceAll(rel, `\`, "/"), "/")
	if rel == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(rel, "/") {
		s = strings.TrimSpace(s)
		if s == "" || s == "." || s == ".." {
			continue
		}
		out = append(out, s)
	}
	return out
}

func isAlreadyExists(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "已存在")
}
