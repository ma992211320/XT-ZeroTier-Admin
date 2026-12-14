package account

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const savedName = "login-saved.json"

// Saved 本机记住的登录邮箱与密码（磁盘上 password 为密文）。
type Saved struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func savedPath() (string, error) {
	d, err := dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, savedName), nil
}

// LoadSaved 读记住的登录。没有文件或解不开返回空结构，不报错。
func LoadSaved() (Saved, error) {
	var empty Saved
	p, err := savedPath()
	if err != nil {
		return empty, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return empty, nil
		}
		return empty, err
	}
	var s Saved
	if json.Unmarshal(b, &s) != nil {
		return empty, nil
	}
	plain, err := unprotect(s.Password)
	if err != nil {
		return empty, nil
	}
	s.Email = strings.TrimSpace(s.Email)
	s.Password = plain
	return s, nil
}

// SaveSaved 记住邮箱和密码。
func SaveSaved(email, password string) error {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return ClearSaved()
	}
	enc, err := protect(password)
	if err != nil {
		return err
	}
	p, err := savedPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(Saved{Email: email, Password: enc}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

// ClearSaved 删除记住的登录。
func ClearSaved() error {
	p, err := savedPath()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
