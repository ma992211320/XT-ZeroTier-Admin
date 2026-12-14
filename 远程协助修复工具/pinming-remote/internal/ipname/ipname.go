// Package ipname 从管理面板拉取「受管 IP → 人员名称」，把
// 192.168.42.154(DEMO-PC-01) 显示成 192.168.42.154 示例成员甲电脑。
// 数据链：面板接口（带令牌）→ 本地缓存 ip-names.json → exe 同目录 ip-name-map.json 手工覆盖。
// 拉取失败不阻断检测，用上一次缓存兜底。
package ipname

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// apiResp 面板 GET /api/networks/{nwid}/ip-names 的返回体。
type apiResp struct {
	Success     bool              `json:"success"`
	NetworkID   string            `json:"network_id"`
	GeneratedAt string            `json:"generated_at"`
	Count       int               `json:"count"`
	IPNames     map[string]string `json:"ip_names"`
	Message     string            `json:"message"`
}

// cacheFile 本地缓存格式（%APPDATA%\PinmingRemoteAssist\ip-names.json）。
type cacheFile struct {
	NetworkID   string            `json:"networkId"`
	GeneratedAt string            `json:"generatedAt"`
	FetchedAt   string            `json:"fetchedAt"`
	IPNames     map[string]string `json:"ipNames"`
}

// Result 加载结果。Names 永不为 nil；Note 供界面显示，Warn 为拉取失败原因。
type Result struct {
	Names map[string]string
	Note  string
	Warn  string
}

// Load 拉取并合并人名映射。apiBase/token/nwid 任一为空则只走缓存和本地文件。
func Load(apiBase, token, nwid, cachePath string, timeout time.Duration) Result {
	r := Result{Names: map[string]string{}}

	configured := apiBase != "" && token != "" && nwid != ""
	if configured {
		m, generatedAt, err := fetch(apiBase, token, nwid, timeout)
		if err == nil {
			r.Names = m
			r.Note = fmt.Sprintf("%d 条，来自面板（更新于 %s）", len(m), shortTime(generatedAt))
			saveCache(cachePath, cacheFile{
				NetworkID:   nwid,
				GeneratedAt: generatedAt,
				FetchedAt:   time.Now().Format("2006-01-02 15:04:05"),
				IPNames:     m,
			})
		} else {
			r.Warn = "拉取人员名称失败: " + err.Error()
		}
	}

	if len(r.Names) == 0 {
		if c := readCache(cachePath); c != nil && (nwid == "" || strings.EqualFold(c.NetworkID, nwid)) {
			r.Names = c.IPNames
			r.Note = fmt.Sprintf("%d 条，用本地缓存（拉取于 %s）", len(c.IPNames), c.FetchedAt)
		}
	}

	// exe 同目录 ip-name-map.json：现场完全离线时手工放置，优先级最高。
	if overlay := readOverlay(); len(overlay) > 0 {
		for k, v := range overlay {
			if v != "" {
				r.Names[k] = v
			}
		}
		if r.Note == "" {
			r.Note = fmt.Sprintf("%d 条，来自本地 ip-name-map.json", len(r.Names))
		}
	}
	return r
}

func fetch(apiBase, token, nwid string, timeout time.Duration) (map[string]string, string, error) {
	url := strings.TrimRight(apiBase, "/") + "/api/networks/" + nwid + "/ip-names"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	var body apiResp
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, "", fmt.Errorf("HTTP %d，返回不是JSON", resp.StatusCode)
	}
	if !body.Success {
		msg := body.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, "", fmt.Errorf("%s", msg)
	}
	if body.IPNames == nil {
		body.IPNames = map[string]string{}
	}
	return body.IPNames, body.GeneratedAt, nil
}

func readCache(path string) *cacheFile {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var c cacheFile
	if json.Unmarshal(b, &c) != nil || len(c.IPNames) == 0 {
		return nil
	}
	return &c
}

func saveCache(path string, c cacheFile) {
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	b, _ := json.MarshalIndent(c, "", "  ")
	_ = os.WriteFile(path, b, 0o644)
}

func readOverlay() map[string]string {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	dir := filepath.Dir(exe)
	for _, p := range []string{
		filepath.Join(dir, "ip-name-map.json"),
		filepath.Join(dir, "data", "ip-name-map.json"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		b = []byte(strings.TrimPrefix(string(b), "\xEF\xBB\xBF"))
		m := map[string]string{}
		if json.Unmarshal(b, &m) == nil && len(m) > 0 {
			return m
		}
	}
	return nil
}

// shortTime 把 ISO 时间截成 "01-02 15:04" 便于显示；解析不了原样返回。
func shortTime(iso string) string {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, iso); err == nil {
			return t.Format("01-02 15:04")
		}
	}
	if iso == "" {
		return "未知时间"
	}
	return iso
}
