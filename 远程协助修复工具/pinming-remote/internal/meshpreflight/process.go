package meshpreflight

import "strings"

type Process struct {
	PID     uint32 `json:"pid"`
	Parent  uint32 `json:"parent"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Covered bool   `json:"covered"`
	Detail  string `json:"detail"`
}

// Coverage finds currently running roots and descendants. It does not infer
// shared node.exe ownership, inspect command lines, or promise future children.
func Coverage(processes []Process, paths []string) []Process {
	protected := map[string]bool{}
	for _, p := range paths {
		protected[strings.ToLower(p)] = true
	}
	selected := map[uint32]bool{}
	for _, p := range processes {
		if p.Path != "" && protected[strings.ToLower(p.Path)] {
			selected[p.PID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, p := range processes {
			if !selected[p.PID] && selected[p.Parent] {
				selected[p.PID], changed = true, true
			}
		}
	}
	var result []Process
	for _, p := range processes {
		if !selected[p.PID] {
			continue
		}
		p.Covered = p.Path != "" && protected[strings.ToLower(p.Path)]
		if p.Covered {
			p.Detail = "路径已配置；实际阻断状态见后台保护检查"
		} else if p.Path == "" {
			p.Detail = "子进程路径不可读取，覆盖范围未知"
		} else {
			p.Detail = "子进程未加入保护；如会联网，请添加此路径后保存"
		}
		result = append(result, p)
	}
	return result
}
