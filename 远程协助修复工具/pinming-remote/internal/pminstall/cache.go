package pminstall

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func stripBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

func readPMBoxSoftwareCache(data []byte) (*PMBoxSoftDictionary, error) {
	data = stripBOM(data)
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("解析品茗盒子软件缓存失败: 文件为空")
	}
	var result PMBoxSoftDictionary
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("解析品茗盒子软件缓存失败: %w", err)
	}
	return &result, nil
}

func isPMBoxInstallCandidate(item PMBoxSoftware) bool {
	return item.IsMainVersion &&
		strings.TrimSpace(item.InstallLocation) != "" &&
		strings.TrimSpace(item.ExeName) != ""
}

func cacheFreshness(now, mod time.Time) (level, warning string) {
	if mod.IsZero() {
		return "unknown", ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	age := now.Sub(mod)
	if age < 0 {
		age = 0
	}
	switch {
	case age <= 24*time.Hour:
		return "fresh", ""
	case age <= 7*24*time.Hour:
		return "aging", "品茗盒子工作台数据可能过期，建议打开品茗盒子刷新后重新检测。"
	default:
		return "stale", "品茗盒子工作台数据较旧，建议打开品茗盒子刷新后重新检测。"
	}
}

func updateText(item InstalledPMSoftware, freshness string) string {
	if item.PMBoxVisibility != PMBoxVisible {
		if item.PMBoxVisibility == PMBoxUnavailable {
			return "无法判断（未读取盒子缓存）"
		}
		return "盒子未收录，无缓存更新状态"
	}
	if freshness == "stale" || freshness == "unknown" {
		return "未知，盒子缓存已过期"
	}
	item.UpdateSource = "品茗盒子缓存"
	if item.HasUpdate {
		return "品茗盒子缓存显示有更新"
	}
	return "品茗盒子缓存显示无需更新"
}
