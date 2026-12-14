package meshdesk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"pinming-remote/internal/meshapps"
	"pinming-remote/internal/winsys"
)

type applicationDiscovery struct {
	Candidates []meshapps.Candidate `json:"candidates"`
	Detail     string               `json:"detail"`
	UpdatedAt  string               `json:"updatedAt"`
}

// DiscoverApplications is read-only: enumerate current processes, common CLI /
// desktop locations, PATH, registered App Paths and the user's MSIX installs.
// No candidate, shell shim, script or discovered command is ever executed.
func (a *App) DiscoverApplications() applicationDiscovery {
	home, _ := os.UserHomeDir()
	input := meshapps.Input{Home: home, Local: os.Getenv("LOCALAPPDATA"), Roaming: os.Getenv("APPDATA"), ProgramFiles: os.Getenv("ProgramFiles"), ProgramFilesX86: os.Getenv("ProgramFiles(x86)"), PathDirs: filepath.SplitList(os.Getenv("PATH")), Configured: loadRuleSettings().Applications}
	processes, _ := runningProcesses()
	nodeCount := 0
	for _, process := range processes {
		p := meshapps.Process{PID: process.PID, Parent: process.Parent, Path: process.Path}
		if strings.EqualFold(filepath.Base(p.Path), "node.exe") && nodeCount < 64 {
			p.Args, _ = nativeProcessArgs(process.PID)
			nodeCount++
		}
		input.Processes = append(input.Processes, p)
	}
	for _, hive := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			for _, app := range []struct{ id, exe string }{{"claude", "claude.exe"}, {"codex", "codex.exe"}, {"codex", "ChatGPT.exe"}} {
				key, err := registry.OpenKey(hive, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+app.exe, registry.QUERY_VALUE|view)
				if err != nil {
					continue
				}
				path, _, err := key.GetStringValue("")
				key.Close()
				if err == nil {
					input.Registered = append(input.Registered, meshapps.Candidate{ID: app.id, Path: strings.Trim(path, `"`), Source: "Windows 应用注册"})
				}
			}
		}
	}
	// The command is fixed and reads package metadata only, not process arguments.
	systemDirectory, directoryErr := windows.GetSystemDirectory()
	var output string
	err := directoryErr
	if err == nil {
		output, err = winsys.RunHidden(6*time.Second, filepath.Join(systemDirectory, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new(); ConvertTo-Json -Compress -InputObject @(Get-AppxPackage | Where-Object {$_.Name -match '(?i)(OpenAI\.(ChatGPT|Codex)|Anthropic|Claude)'} | Select-Object Name,InstallLocation)`)
	}
	detail := "自动检测运行进程、用户/系统安装目录、PATH 和编辑器扩展。未找到时请先运行一次目标程序，再重新检测。"
	if err == nil && len(output) < 1<<20 {
		var packages []struct{ Name, InstallLocation string }
		if json.Unmarshal([]byte(strings.TrimSpace(output)), &packages) == nil {
			for _, pkg := range packages {
				for _, entry := range []struct{ id, name string }{{"claude", "Claude.exe"}, {"codex", "ChatGPT.exe"}, {"codex", "Codex.exe"}} {
					for _, sub := range []string{"", "app", "bin"} {
						input.Registered = append(input.Registered, meshapps.Candidate{ID: entry.id, Path: filepath.Join(pkg.InstallLocation, sub, entry.name), Source: "Microsoft Store / MSIX"})
					}
				}
			}
		}
	} else {
		detail += " 部分商店应用信息不可读；正在运行的程序仍可识别。"
	}
	return applicationDiscovery{Candidates: meshapps.Discover(input), Detail: detail, UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
}
