package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

// 引导配置：只存「项目库在哪」和「管理员令牌」这两件事，放 ProgramData。
// 其余全部元数据都在项目库自己的 _系统/meta.db 里，跟着数据盘走，
// 换机器时把盘搬过去、重填一次根目录就能接上。

// Bootstrap 引导配置。
type Bootstrap struct {
	Root          string `json:"root"`
	APIPort       int    `json:"apiPort"`
	DiscoveryPort int    `json:"discoveryPort"`
	AdminToken    string `json:"adminToken"`
	PanelBase     string `json:"panelBase,omitempty"`
}

// bootstrapPath 引导配置文件位置。
func bootstrapPath() string {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		if runtime.GOOS == "windows" {
			dir = `C:\ProgramData`
		} else {
			dir = filepath.Join(os.TempDir(), "pinming-projects")
		}
	}
	return filepath.Join(dir, "PinmingProjects", "storaged.json")
}

// loadBootstrap 读引导配置；不存在时生成一份带随机管理员令牌的默认配置。
func loadBootstrap() (*Bootstrap, error) {
	path := bootstrapPath()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		bs := &Bootstrap{
			APIPort:       proto.DefaultAPIPort,
			DiscoveryPort: proto.DefaultDiscoveryPort,
			AdminToken:    store.NewSecret(),
			// 配置丢了（CS1.0.20 升级时误删过）：本机只有一个项目库就自动绑回去，授权在项目库 _系统 里也有一份，会一起恢复
			Root: findOnlyLibrary(),
		}
		if err := saveBootstrap(bs); err != nil {
			return nil, err
		}
		return bs, nil
	}
	if err != nil {
		return nil, err
	}
	var bs Bootstrap
	if err := json.Unmarshal(b, &bs); err != nil {
		return nil, err
	}
	if bs.APIPort == 0 {
		bs.APIPort = proto.DefaultAPIPort
	}
	if bs.DiscoveryPort == 0 {
		bs.DiscoveryPort = proto.DefaultDiscoveryPort
	}
	if bs.AdminToken == "" {
		bs.AdminToken = store.NewSecret()
		_ = saveBootstrap(&bs)
	}
	return &bs, nil
}

// saveBootstrap 落盘并把权限收紧到管理员。
func saveBootstrap(bs *Bootstrap) error {
	path := bootstrapPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(bs, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	// 管理员令牌等同于这台储存端的最高权限，普通用户不许读
	restrictToAdmins(filepath.Dir(path))
	return nil
}

// findOnlyLibrary 在各个磁盘的根目录和下面两层找项目库（有 _系统 文件夹的目录），正好一个才返回。
// 几个都像就不猜，让用户自己选。
func findOnlyLibrary() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	skip := map[string]bool{"windows": true, "program files": true, "program files (x86)": true, "programdata": true,
		"system volume information": true, "recovery": true, "perflogs": true, "$recycle.bin": true, "appdata": true}
	isLib := func(dir string) bool {
		fi, err := os.Stat(filepath.Join(dir, store.SysDir))
		return err == nil && fi.IsDir()
	}
	subdirs := func(dir string) []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil
		}
		var out []string
		for _, e := range entries {
			n := e.Name()
			if !e.IsDir() || skip[strings.ToLower(n)] || strings.HasPrefix(n, "$") || strings.HasPrefix(n, ".") || n == store.SysDir {
				continue
			}
			out = append(out, filepath.Join(dir, n))
		}
		return out
	}
	var found []string
	for c := 'C'; c <= 'Z'; c++ {
		drive := string(c) + `:\`
		if _, err := os.Stat(drive); err != nil {
			continue
		}
		if isLib(drive) {
			found = append(found, drive)
		}
		for _, d1 := range subdirs(drive) {
			if isLib(d1) {
				found = append(found, d1)
				continue
			}
			for _, d2 := range subdirs(d1) {
				if isLib(d2) {
					found = append(found, d2)
				}
			}
		}
		if len(found) > 1 {
			return ""
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}
