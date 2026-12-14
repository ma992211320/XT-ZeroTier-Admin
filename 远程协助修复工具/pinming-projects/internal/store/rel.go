package store

import (
	"strings"
)

// MaxRelDepth 分类内相对目录最多层数，与扫描共享一致，防止恶意深路径。
const MaxRelDepth = 16

// NormRel 规范化分类内相对目录，正斜杠、无首尾斜杠。非法段返回错误。
func NormRel(rel string) (string, error) {
	parts, err := SplitRel(rel)
	if err != nil {
		return "", err
	}
	return strings.Join(parts, "/"), nil
}

// SplitRel 把相对路径拆成已校验的名字段。
func SplitRel(rel string) ([]string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return nil, nil
	}
	raw := strings.Split(rel, "/")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" || p == "." {
			continue
		}
		s, err := SanitizeName(p)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if len(out) > MaxRelDepth {
		return nil, ErrBadName
	}
	return out, nil
}

func joinWhere(parts ...string) string {
	var out []string
	for _, p := range parts {
		p = strings.Trim(strings.ReplaceAll(p, "\\", "/"), "/")
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "/")
}

func splitNamePath(rel string) (parent, name string) {
	rel = strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/")
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return "", rel
	}
	return rel[:i], rel[i+1:]
}

func nameContains(name, q string) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(q))
}
