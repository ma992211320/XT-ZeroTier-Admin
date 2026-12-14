package main

import "strings"

type AppRunningState struct {
	Key     string `json:"key"`
	Running bool   `json:"running"`
	Known   bool   `json:"known"`
}
type RunningSnapshot struct {
	OK   bool              `json:"ok"`
	Apps []AppRunningState `json:"apps"`
}
type runningProcess struct {
	name, path string
	readable   bool
}

func runningForPaths(paths []string, processes []runningProcess) (bool, bool) {
	unknown := false
	for _, p := range processes {
		for _, path := range paths {
			if path == "" {
				continue
			}
			name := path[strings.LastIndexAny(path, `\/`)+1:]
			if !strings.EqualFold(name, p.name) {
				continue
			}
			if p.readable && sameWinPath(path, p.path) {
				return true, true
			}
			if !p.readable {
				unknown = true
			}
		}
	}
	return false, !unknown
}
