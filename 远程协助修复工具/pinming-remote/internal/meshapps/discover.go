// Package meshapps discovers executable locations without launching programs or
// interpreting a command string. Only existing, canonical local exe paths leave
// this package; unknown Node runtimes are never silently selected.
package meshapps

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pinming-remote/internal/meshrule"
)

type Candidate struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Path          string `json:"path"`
	Source        string `json:"source"`
	Running       bool   `json:"running"`
	SharedRuntime bool   `json:"sharedRuntime"`
	AutoSelect    bool   `json:"autoSelect"`
}
type Process struct {
	PID    uint32
	Parent uint32
	Path   string
	Args   []string
}
type Input struct {
	Home, Local, Roaming, ProgramFiles, ProgramFilesX86 string
	PathDirs                                            []string
	Processes                                           []Process
	Registered                                          []Candidate
	Configured                                          []meshrule.ApplicationPolicy
}

func identity(path string) (string, string) {
	switch strings.ToLower(filepath.Base(path)) {
	case "claude.exe":
		return "claude", "Claude / Claude Code"
	case "codex.exe":
		return "codex", "Codex"
	case "chatgpt.exe":
		return "codex", "ChatGPT"
	}
	return "", ""
}
func Discover(input Input) []Candidate {
	var result []Candidate
	seen := map[string]int{}
	add := func(c Candidate) {
		if c.ID != "claude" && c.ID != "codex" {
			return
		}
		if !filepath.IsAbs(c.Path) || strings.HasPrefix(c.Path, `\\`) || !strings.EqualFold(filepath.Ext(c.Path), ".exe") {
			return
		}
		canonical, err := filepath.EvalSymlinks(c.Path)
		if err != nil {
			return
		}
		info, err := os.Stat(canonical)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		c.Path = canonical
		if c.Name == "" {
			_, c.Name = identity(canonical)
			if c.Name == "" {
				c.Name = "已配置程序"
			}
		}
		c.SharedRuntime = strings.EqualFold(filepath.Base(canonical), "node.exe") || c.SharedRuntime
		c.AutoSelect = !c.SharedRuntime
		key := c.ID + "/" + strings.ToLower(canonical)
		if index, ok := seen[key]; ok {
			result[index].Running = result[index].Running || c.Running
			return
		}
		seen[key] = len(result)
		result = append(result, c)
	}
	// Existing user selections survive rescans, including portable applications.
	for _, policy := range input.Configured {
		for _, path := range policy.Paths {
			add(Candidate{ID: policy.ID, Path: path, Source: "已保存配置"})
		}
	}
	for _, process := range input.Processes {
		if id, name := identity(process.Path); id != "" {
			add(Candidate{ID: id, Name: name, Path: process.Path, Source: "正在运行", Running: true})
		}
		if strings.EqualFold(filepath.Base(process.Path), "node.exe") {
			for _, arg := range process.Args {
				clean := strings.ToLower(filepath.ToSlash(arg))
				id := ""
				if strings.HasSuffix(clean, "/node_modules/@anthropic-ai/claude-code/cli.js") {
					id = "claude"
				}
				if strings.HasSuffix(clean, "/node_modules/@openai/codex/bin/codex.js") {
					id = "codex"
				}
				if id != "" && filepath.IsAbs(arg) {
					if info, err := os.Stat(arg); err == nil && info.Mode().IsRegular() {
						add(Candidate{ID: id, Name: "Node.js CLI（共享运行时）", Path: process.Path, Source: "运行中的官方 CLI", Running: true, SharedRuntime: true})
					}
				}
			}
		}
	}
	// Embedded WebView processes use a shared executable. Offer it only when a
	// current parent chain leads to a recognized app, and require explicit choice.
	byPID := map[uint32]Process{}
	for _, process := range input.Processes {
		if process.PID != 0 {
			byPID[process.PID] = process
		}
	}
	for _, process := range input.Processes {
		if !strings.EqualFold(filepath.Base(process.Path), "msedgewebview2.exe") {
			continue
		}
		parent := process.Parent
		for depth := 0; parent != 0 && depth < 12; depth++ {
			ancestor, ok := byPID[parent]
			if !ok {
				break
			}
			if id, _ := identity(ancestor.Path); id != "" {
				add(Candidate{ID: id, Name: "内嵌浏览器（共享 WebView2）", Path: process.Path, Source: "目标应用的运行中子进程", Running: true, SharedRuntime: true})
				break
			}
			if ancestor.Parent == parent {
				break
			}
			parent = ancestor.Parent
		}
	}
	for _, candidate := range input.Registered {
		add(candidate)
	}
	scan := func(root, source string, patterns ...string) {
		if root == "" || !filepath.IsAbs(root) || strings.HasPrefix(root, `\\`) {
			return
		}
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
			for _, path := range matches {
				if id, name := identity(path); id != "" {
					add(Candidate{ID: id, Name: name, Path: path, Source: source})
				}
			}
		}
	}
	scan(input.Home, "用户安装目录", ".local/bin/claude.exe", ".local/bin/codex.exe", ".bun/bin/claude.exe", ".bun/bin/codex.exe", "scoop/shims/claude.exe", "scoop/shims/codex.exe")
	scan(input.Local, "应用安装目录", "AnthropicClaude/claude.exe", "AnthropicClaude/app-*/claude.exe", "Claude/claude.exe", "Claude/app-*/claude.exe", "Programs/Claude/claude.exe", "Programs/Claude/app-*/claude.exe", "Programs/ChatGPT/ChatGPT.exe", "Programs/Codex/Codex.exe", "Microsoft/WinGet/Links/claude.exe", "Microsoft/WinGet/Links/codex.exe", "Microsoft/WinGet/Packages/Anthropic.ClaudeCode_*/claude.exe")
	for _, root := range []string{input.ProgramFiles, input.ProgramFilesX86} {
		scan(root, "系统安装目录", "Claude/claude.exe", "AnthropicClaude/claude.exe", "ChatGPT/ChatGPT.exe", "Codex/Codex.exe")
	}
	for _, editor := range []string{".vscode", ".vscode-insiders", ".cursor", ".windsurf"} {
		scan(input.Home, "编辑器扩展", editor+"/extensions/anthropic.claude-code-*/resources/native-binary/claude.exe", editor+"/extensions/openai.chatgpt-*/bin/windows-x86_64/codex.exe", editor+"/extensions/openai.chatgpt-*/bin/windows-aarch64/codex.exe")
	}
	roots := append([]string{}, input.PathDirs...)
	if input.Roaming != "" {
		roots = append(roots, filepath.Join(input.Roaming, "npm"))
	}
	if input.Local != "" {
		roots = append(roots, filepath.Join(input.Local, "pnpm"))
	}
	for i, root := range roots {
		if i >= 96 {
			break
		}
		scan(root, "PATH / CLI 安装目录", "claude.exe", "codex.exe", "node_modules/@openai/codex/vendor/*/codex/codex.exe", "node_modules/@openai/codex-win32-*/vendor/*/codex/codex.exe", "node_modules/@openai/codex/node_modules/@openai/codex-win32-*/vendor/*/codex/codex.exe", "node_modules/@anthropic-ai/claude-code/vendor/*/claude.exe")
	}
	// An installed JS CLI is evidence for offering its Node host, not permission to
	// protect every Node process. SharedRuntime stays unchecked unless selected.
	for _, root := range roots {
		if root == "" || !filepath.IsAbs(root) || strings.HasPrefix(root, `\\`) {
			continue
		}
		for _, pkg := range []struct{ id, entry string }{{"claude", "node_modules/@anthropic-ai/claude-code/cli.js"}, {"codex", "node_modules/@openai/codex/bin/codex.js"}} {
			if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(pkg.entry))); err != nil || !info.Mode().IsRegular() {
				continue
			}
			nodeDirs := append([]string{root}, input.PathDirs...)
			for _, dir := range nodeDirs {
				add(Candidate{ID: pkg.id, Name: "Node.js CLI（共享运行时）", Path: filepath.Join(dir, "node.exe"), Source: "已安装官方 npm CLI", SharedRuntime: true})
			}
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].ID != result[j].ID {
			return result[i].ID < result[j].ID
		}
		if result[i].Running != result[j].Running {
			return result[i].Running
		}
		return strings.ToLower(result[i].Path) < strings.ToLower(result[j].Path)
	})
	return result
}
