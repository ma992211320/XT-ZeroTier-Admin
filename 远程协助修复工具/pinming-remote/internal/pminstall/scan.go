package pminstall

import (
	"context"
	"path/filepath"
	"strings"
)

func (e *Env) scanDirs(ctx context.Context) []foundExe {
	if ctx == nil {
		ctx = context.Background()
	}
	var out []foundExe
	seen := map[string]bool{}
	for _, root := range e.Drives() {
		if ctx.Err() != nil {
			break
		}
		e.walkKnown(ctx, filepath.Join(root, "PinMing"), 0, &out, seen)
		entries, err := e.ReadDir(root)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if ctx.Err() != nil {
				break
			}
			if !ent.IsDir() || !strings.Contains(ent.Name(), "品茗") {
				continue
			}
			if skipDirName(ent.Name()) {
				continue
			}
			e.walkKnown(ctx, filepath.Join(root, ent.Name()), 0, &out, seen)
		}
	}
	return out
}

func (e *Env) walkKnown(ctx context.Context, root string, depth int, out *[]foundExe, seen map[string]bool) {
	if ctx.Err() != nil || depth > 4 {
		return
	}
	if shouldSkipDir(root) {
		return
	}
	if !e.dirExists(root) {
		return
	}
	entries, err := e.ReadDir(root)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ctx.Err() != nil {
			return
		}
		name := ent.Name()
		p := filepath.Join(root, name)
		if ent.IsDir() {
			if skipDirName(name) {
				continue
			}
			e.walkKnown(ctx, p, depth+1, out, seen)
			continue
		}
		if !isKnownBusiness(name) || isExcludedName(name) || isExcludedPath(p) {
			continue
		}
		if !e.fileExists(p) {
			continue
		}
		key := normalizePath(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		*out = append(*out, foundExe{
			Path:   p,
			Source: "目录扫描",
			Exists: true,
		})
	}
}
