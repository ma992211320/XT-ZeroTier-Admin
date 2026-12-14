// Package softmap 提供 SoftId -> 中文软件名 的映射。
// 映射表来自锁主机 ServerConfig.ini [SoftId] 段，随 exe 内置；
// 加载顺序：内置 softid-map.json → exe 旁 / data/softid-map.json → softid-map.local.json。
// local 文件只补未知 ID，不覆盖表内已有名称。
package softmap

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

//go:embed softid-map.json
var embedded []byte

var (
	once sync.Once
	m    map[string]string
)

// stripBOM 去掉 UTF-8 BOM（json.Unmarshal 遇到 BOM 会直接失败）。
func stripBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

func load() {
	m = map[string]string{}
	_ = json.Unmarshal(stripBOM(embedded), &m)
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	for _, p := range []string{
		filepath.Join(dir, "softid-map.json"),
		filepath.Join(dir, "data", "softid-map.json"),
	} {
		mergeFile(m, p, true)
	}
	for _, p := range []string{
		filepath.Join(dir, "softid-map.local.json"),
		filepath.Join(dir, "data", "softid-map.local.json"),
	} {
		mergeFile(m, p, false)
	}
}

func mergeFile(dst map[string]string, path string, overwrite bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	mergeJSON(dst, b, overwrite)
}

func mergeJSON(dst map[string]string, b []byte, overwrite bool) {
	ext := map[string]string{}
	if json.Unmarshal(stripBOM(b), &ext) != nil {
		return
	}
	for k, v := range ext {
		if v == "" {
			continue
		}
		if !overwrite {
			if cur, ok := dst[k]; ok && cur != "" {
				continue
			}
		}
		dst[k] = v
	}
}

// Name 返回软件中文名；未知 ID 返回「未知软件（ID xxx）」。
func Name(id string) string {
	once.Do(load)
	if n, ok := m[id]; ok && n != "" {
		return n
	}
	if id == "" {
		return ""
	}
	return "未知软件（ID " + id + "）"
}

// NameOrEmpty 返回软件中文名，未知返回空串（Agent 侧行为）。
func NameOrEmpty(id string) string {
	once.Do(load)
	return m[id]
}

// Merge 合并额外映射（如锁主机 ServerConfig.ini 解析结果，优先级更高）。
func Merge(extra map[string]string) {
	once.Do(load)
	for k, v := range extra {
		if v != "" {
			m[k] = v
		}
	}
}
