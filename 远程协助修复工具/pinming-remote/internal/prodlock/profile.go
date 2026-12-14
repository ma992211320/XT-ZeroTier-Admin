package prodlock

import "strings"

// detectProfile 识别修复策略。Wocai.exe /「新我材助手」/ SoftId 261 用我材专项；
// 其它独立客户端先用同一套保守策略（只改 LoadNetUrl 与 Online）。
func detectProfile(exePath, productName string, softID int) string {
	base := strings.ToLower(baseOf(exePath))
	if base == "wocai.exe" {
		return ProfileWocai
	}
	if strings.Contains(productName, "新我材助手") || strings.Contains(productName, "我材助手") {
		return ProfileWocai
	}
	if softID == wocaiSoftID {
		return ProfileWocai
	}
	return ProfileDefault
}

func defaultSoftID(profile string, got int) int {
	if got > 0 {
		return got
	}
	if profile == ProfileWocai {
		return wocaiSoftID
	}
	return 0
}

func displayName(opt Options, profile string) string {
	if n := strings.TrimSpace(opt.Name); n != "" {
		return n
	}
	if n := strings.TrimSpace(opt.ProductName); n != "" {
		return n
	}
	if profile == ProfileWocai {
		return "我材助手"
	}
	b := baseOf(opt.ExePath)
	if b != "" {
		return b
	}
	return "业务软件"
}
