package drivesync

import (
	"path/filepath"
	"strings"

	"pinming-projects/internal/store"
)

// Action 一轮对齐要对某个相对路径做的事。
type Action string

const (
	ActUpload       Action = "upload"
	ActDownload     Action = "download"
	ActDeleteLocal  Action = "delete_local"
	ActDeleteRemote Action = "delete_remote"
	ActSkip         Action = "skip"
	ActConflict     Action = "conflict"
)

// LocalFile 本机同步树里的一个文件。
type LocalFile struct {
	Path string
	Hash string
	Size int64
}

// RemoteFile 储存端清单里的一个文件。
type RemoteFile struct {
	Path       string
	Hash       string
	Size       int64
	LockDevice string
	IsDir      bool
}

// Decision 对单个路径的结论。
type Decision struct {
	Action Action
	Path   string
	Reason string
}

// IsJunk 与储存端一致：临时文件不参与同步。
func IsJunk(name string) bool {
	return store.IsDriveJunk(filepath.Base(name))
}

const (
	deleteGuardFloor = 20
	deleteGuardPct   = 30
)

// Plan 以哈希和基线对齐，两边都变则不自动选边。
// unreadable 里的路径一律跳过：不上传、不下载覆盖、不删任一侧、不改基线。
func Plan(local []LocalFile, remote []RemoteFile, baseline map[string]string, deviceID string, unreadable map[string]bool) []Decision {
	if baseline == nil {
		baseline = map[string]string{}
	}
	unread := map[string]bool{}
	for p, ok := range unreadable {
		if ok && p != "" {
			unread[normPath(p)] = true
		}
	}
	lm := map[string]LocalFile{}
	for _, f := range local {
		if f.Path == "" || IsJunk(f.Path) {
			continue
		}
		lm[normPath(f.Path)] = f
	}
	rm := map[string]RemoteFile{}
	for _, f := range remote {
		if f.Path == "" || IsJunk(f.Path) || f.IsDir {
			continue
		}
		rm[normPath(f.Path)] = f
	}
	seen := map[string]bool{}
	var out []Decision
	add := func(d Decision) {
		if d.Path == "" || seen[d.Path] {
			return
		}
		seen[d.Path] = true
		out = append(out, d)
	}

	for path, lf := range lm {
		if unread[path] {
			add(Decision{Action: ActSkip, Path: path, Reason: "本机读不到，已跳过"})
			continue
		}
		rf, hasR := rm[path]
		base, hasB := baseline[path]
		if !hasR {
			if hasB {
				if lf.Hash == base {
					add(Decision{Action: ActDeleteLocal, Path: path, Reason: "远端已删除"})
				} else {
					add(Decision{Action: ActConflict, Path: path, Reason: "本地未上传，且远端已删除"})
				}
				continue
			}
			if lockedByOther(rf, deviceID) {
				add(Decision{Action: ActSkip, Path: path, Reason: "他机正在编辑，本机改动不上传"})
				continue
			}
			add(Decision{Action: ActUpload, Path: path})
			continue
		}
		if lf.Hash == rf.Hash {
			add(Decision{Action: ActSkip, Path: path})
			continue
		}
		if hasB && lf.Hash == base && rf.Hash != base {
			add(Decision{Action: ActDownload, Path: path, Reason: "远端已更新"})
			continue
		}
		if hasB && rf.Hash == base && lf.Hash != base {
			if rf.LockDevice != "" && rf.LockDevice != deviceID {
				add(Decision{Action: ActSkip, Path: path, Reason: "他机正在编辑，本机改动不上传"})
				continue
			}
			add(Decision{Action: ActUpload, Path: path})
			continue
		}
		if !hasB {
			if rf.LockDevice != "" && rf.LockDevice != deviceID {
				add(Decision{Action: ActSkip, Path: path, Reason: "他机正在编辑，本机改动不上传"})
				continue
			}
			add(Decision{Action: ActConflict, Path: path, Reason: "两边都有且对不上，请先处理后再同步"})
			continue
		}
		add(Decision{Action: ActConflict, Path: path, Reason: "两边相对上次同步都改过，请先关闭占用方或处理本地未上传的副本"})
	}

	for path, rf := range rm {
		if unread[path] {
			add(Decision{Action: ActSkip, Path: path, Reason: "本机读不到，已跳过"})
			continue
		}
		if _, hasL := lm[path]; hasL {
			continue
		}
		base, hasB := baseline[path]
		if hasB {
			if rf.Hash == base {
				if rf.LockDevice != "" && rf.LockDevice != deviceID {
					add(Decision{Action: ActSkip, Path: path, Reason: "他机正在编辑"})
					continue
				}
				add(Decision{Action: ActDeleteRemote, Path: path, Reason: "本机已删除"})
				continue
			}
			add(Decision{Action: ActConflict, Path: path, Reason: "远端已变，本地已删除"})
			continue
		}
		add(Decision{Action: ActDownload, Path: path})
	}
	return out
}

// GuardDeletes 大批量删除或远端清单被掏空时熔断。
// 任一类删除 > 20 且超过基线条目 30%，或基线非空而远端文件为空，则去掉所有删除。
// confirmed 为真时本轮不熔断。
func GuardDeletes(decisions []Decision, baselineCount int, remoteEmpty, confirmed bool) (out []Decision, paused bool, pendingLocal, pendingRemote int) {
	for _, d := range decisions {
		switch d.Action {
		case ActDeleteLocal:
			pendingLocal++
		case ActDeleteRemote:
			pendingRemote++
		}
	}
	trip := remoteEmpty && baselineCount > 0
	if overDeleteThreshold(pendingLocal, baselineCount) || overDeleteThreshold(pendingRemote, baselineCount) {
		trip = true
	}
	if confirmed || !trip {
		return decisions, false, 0, 0
	}
	out = make([]Decision, 0, len(decisions))
	for _, d := range decisions {
		if d.Action == ActDeleteLocal || d.Action == ActDeleteRemote {
			continue
		}
		out = append(out, d)
	}
	return out, true, pendingLocal, pendingRemote
}

func overDeleteThreshold(n, baselineCount int) bool {
	if n <= deleteGuardFloor {
		return false
	}
	if baselineCount <= 0 {
		return true
	}
	return n*100 > baselineCount*deleteGuardPct
}

func lockedByOther(rf RemoteFile, deviceID string) bool {
	return rf.LockDevice != "" && rf.LockDevice != deviceID
}

func normPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	return strings.Trim(p, "/")
}
