// Package ipname 从管理面板拉取「受管 IP → 人员名称」，把
// 示例地址与主机名可映射为管理员设置的设备显示名。
// 数据链：面板接口（带令牌）→ 本地缓存 ip-names.json → exe 同目录 ip-name-map.json 手工覆盖。
// 拉取失败不阻断检测，用上一次缓存兜底。
package ipname

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// apiResp 面板 GET /api/networks/{nwid}/ip-names 的返回体。
type apiResp struct {
	Success     bool                  `json:"success"`
	NetworkID   string                `json:"network_id"`
	GeneratedAt string                `json:"generated_at"`
	Count       int                   `json:"count"`
	IPNames     map[string]string     `json:"ip_names"`
	DeviceNames map[string]DeviceName `json:"device_names"`
	Message     string                `json:"message"`
}

// cacheFile 本地缓存格式（%APPDATA%\PinmingRemoteAssist\ip-names.json）。
type cacheFile struct {
	NetworkID    string                `json:"networkId"`
	GeneratedAt  string                `json:"generatedAt"`
	FetchedAt    string                `json:"fetchedAt"`
	IPNames      map[string]string     `json:"ipNames"`
	DeviceNames  map[string]DeviceName `json:"deviceNames,omitempty"`
	DeviceSource string                `json:"deviceSource,omitempty"`
}

// DeviceName is the name saved for this member in the scoped ZeroTier network.
type DeviceName struct {
	Name string   `json:"name"`
	IPs  []string `json:"ips"`
}

// DeviceNames indexes the panel response by node, with a unique IP fallback for older clients.
type DeviceNames struct {
	byNode map[string]DeviceName
	byIP   map[netip.Addr]string
}

func (d DeviceNames) Lookup(node, ip string) string {
	if node != "" {
		return d.byNode[node].Name
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	return d.byNode[d.byIP[addr.Unmap().WithZone("")]].Name
}

// DeviceSource scopes the cached labels to the current panel, credential and network.
func DeviceSource(apiBase, token, nwid string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimRight(strings.TrimSpace(apiBase), "/")+"\x00"+strings.TrimSpace(token)+"\x00"+strings.ToLower(strings.TrimSpace(nwid)))))
}

func CachedDeviceNames(apiBase, token, nwid, cachePath string) DeviceNames {
	if apiBase == "" || token == "" || nwid == "" {
		return DeviceNames{}
	}
	c := readCache(cachePath)
	if c == nil || c.DeviceSource != DeviceSource(apiBase, token, nwid) {
		return DeviceNames{}
	}
	names := DeviceNames{byNode: c.DeviceNames, byIP: make(map[netip.Addr]string)}
	for node, entry := range c.DeviceNames {
		for _, ip := range entry.IPs {
			addr, err := netip.ParseAddr(ip)
			if err != nil {
				continue
			}
			addr = addr.Unmap().WithZone("")
			if previous, exists := names.byIP[addr]; exists && previous != node {
				names.byIP[addr] = ""
			} else {
				names.byIP[addr] = node
			}
		}
	}
	return names
}

// Result 加载结果。Names 永不为 nil；Note 供界面显示，Warn 为拉取失败原因。
type Result struct {
	Names map[string]string
	Note  string
	Warn  string
}

// Load 拉取并合并人名映射。apiBase/token/nwid 任一为空则只走缓存和本地文件。
func Load(apiBase, token, nwid, cachePath string, timeout time.Duration) Result {
	return load(apiBase, token, nwid, cachePath, timeout, false)
}

// LoadForStorage requests the network labels in addition to the usual account names.
func LoadForStorage(apiBase, token, nwid, cachePath string, timeout time.Duration) Result {
	return load(apiBase, token, nwid, cachePath, timeout, true)
}

func load(apiBase, token, nwid, cachePath string, timeout time.Duration, deviceNames bool) Result {
	r := Result{Names: map[string]string{}}

	configured := apiBase != "" && token != "" && nwid != ""
	if configured {
		body, err := fetch(apiBase, token, nwid, timeout, deviceNames)
		if err == nil {
			r.Names = body.IPNames
			r.Note = fmt.Sprintf("%d 条，来自面板（更新于 %s）", len(body.IPNames), shortTime(body.GeneratedAt))
			cache := cacheFile{
				NetworkID:   nwid,
				GeneratedAt: body.GeneratedAt,
				FetchedAt:   time.Now().Format("2006-01-02 15:04:05"),
				IPNames:     body.IPNames,
			}
			if deviceNames && strings.EqualFold(body.NetworkID, nwid) {
				cache.DeviceNames = body.DeviceNames
				cache.DeviceSource = DeviceSource(apiBase, token, nwid)
			}
			saveCache(cachePath, cache)
		} else {
			r.Warn = "拉取人员名称失败: " + err.Error()
		}
	}

	if len(r.Names) == 0 {
		if c := readCache(cachePath); c != nil && len(c.IPNames) > 0 && (nwid == "" || strings.EqualFold(c.NetworkID, nwid)) {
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

func fetch(apiBase, token, nwid string, timeout time.Duration, deviceNames bool) (apiResp, error) {
	url := strings.TrimRight(apiBase, "/") + "/api/networks/" + nwid + "/ip-names"
	if deviceNames {
		url += "?device_names=1"
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return apiResp{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return apiResp{}, err
	}
	defer resp.Body.Close()

	var body apiResp
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return apiResp{}, fmt.Errorf("HTTP %d，返回不是JSON", resp.StatusCode)
	}
	if !body.Success {
		msg := body.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return apiResp{}, fmt.Errorf("%s", msg)
	}
	if body.IPNames == nil {
		body.IPNames = map[string]string{}
	}
	return body, nil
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
	if json.Unmarshal(b, &c) != nil {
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
	f, err := os.CreateTemp(filepath.Dir(path), "ip-names-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), path)
	}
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
