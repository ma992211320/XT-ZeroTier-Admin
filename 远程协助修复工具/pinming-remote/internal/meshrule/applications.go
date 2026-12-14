package meshrule

import (
	"fmt"
	"regexp"
	"strings"
)

// Paths are explicit because npm CLIs may run in a shared node.exe, and browser
// authentication may run in a separate executable. No shared runtime is guessed.
type ApplicationPolicy struct {
	ID    string   `json:"id"`
	Paths []string `json:"paths"`
}

func ProtectsClaude(apps []ApplicationPolicy) bool {
	for _, app := range apps {
		if app.ID == "claude" {
			return true
		}
	}
	return false
}

// Versioned, deliberately narrow templates; third-party telemetry is not matched
// by global keywords. Paths cover additional endpoints used by these executables.
const ApplicationRuleVersion = 1

var ApplicationDomains = map[string][]string{
	"claude": {"anthropic.com", "claude.ai", "claude.com", "clau.de", "claudemcpclient.com", "claudemcpcontent.com", "claudeusercontent.com", "anthropic.auth0.com"},
	"codex":  {"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com", "auth0.openai.com"},
}

var windowsExecutable = regexp.MustCompile(`(?i)^[a-z]:\\[^,\r\n\x00]+\.exe$`)

func ValidateApplications(policies []ApplicationPolicy) error {
	seen := map[string]bool{}
	count := 0
	for _, p := range policies {
		if _, ok := ApplicationDomains[p.ID]; !ok || seen[p.ID] {
			return fmt.Errorf("未知或重复的应用策略：%s", p.ID)
		}
		seen[p.ID] = true
		if len(p.Paths) == 0 {
			return fmt.Errorf("请为 %s 填写实际运行的 exe 完整路径", p.ID)
		}
		for _, path := range p.Paths {
			count++
			if !windowsExecutable.MatchString(path) || strings.TrimSpace(path) != path || strings.Contains(path, `"`) || strings.Contains(path, "..") {
				return fmt.Errorf("无效的 Windows 程序路径：%s", path)
			}
			lower := strings.ToLower(path)
			for _, reserved := range []string{`\xtmeshcore.exe`, `\xtmeshhelper.exe`, `\zerotier-one_x64.exe`, `\zerotier-one_x86.exe`} {
				if strings.HasSuffix(lower, reserved) {
					return fmt.Errorf("不能将组网基础程序加入应用策略")
				}
			}
		}
	}
	if count > 32 {
		return fmt.Errorf("最多保护 32 个程序路径")
	}
	return nil
}
