// Package account 桌面端本机账号会话，令牌用 DPAPI 加密后落用户目录。
package account

import (
	"encoding/json"
	"os"
	"path/filepath"

	"pinming-projects/internal/panel"
)

// File 磁盘上的会话（token 字段存密文或测试环境明文）。
type File struct {
	PanelBase string     `json:"panelBase"`
	Token     string     `json:"token"`
	ExpiresAt string     `json:"expiresAt"`
	User      panel.User `json:"user"`
}

func dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	d := filepath.Join(base, "XT项目管理")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, nil
}

// Dir 会话所在目录（用户端、储存端共用）。
func Dir() string {
	d, _ := dir()
	return d
}

func path() (string, error) {
	d, err := dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "account.json"), nil
}

// Load 读本机会话。没有文件返回 (nil, nil)。
func Load() (*File, error) {
	p, err := path()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	plain, err := unprotect(f.Token)
	if err != nil {
		return nil, err
	}
	f.Token = plain
	return &f, nil
}

// Save 写入会话。
func Save(f *File) error {
	if f == nil {
		return Clear()
	}
	p, err := path()
	if err != nil {
		return err
	}
	enc, err := protect(f.Token)
	if err != nil {
		return err
	}
	cp := *f
	cp.Token = enc
	b, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

// Clear 删除本机会话。
func Clear() error {
	p, err := path()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
