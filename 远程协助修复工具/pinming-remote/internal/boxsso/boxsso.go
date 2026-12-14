// Package boxsso 借 XT盒子的登录：同一个 Windows 用户在 XT盒子里登录过，
// 别的 XT 软件启动时没登录就拿盒子的令牌去 /api/box/handoff 换一份自己的令牌，不用再输密码。
// 盒子令牌用 DPAPI（当前用户）加密存在 %APPDATA%\XTBox\token.bin，只有本人账户能解开。
// pinming-remote 和 pinming-projects 各有一份同样的代码，改一边要同步另一边。
package boxsso

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Dir 盒子的数据目录。
func Dir() string { return filepath.Join(os.Getenv("APPDATA"), "XTBox") }

// TokenPath 盒子令牌文件。
func TokenPath() string { return filepath.Join(Dir(), "token.bin") }

// SaveBoxToken 盒子登录后保存令牌（只给 XT盒子用）。
func SaveBoxToken(token string) error {
	b, err := protect([]byte(token))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0700); err != nil {
		return err
	}
	return os.WriteFile(TokenPath(), b, 0600)
}

// ClearBoxToken 盒子退出登录。
func ClearBoxToken() { _ = os.Remove(TokenPath()) }

// BoxToken 读盒子令牌；没登录或解不开返回空串。
func BoxToken() string {
	b, err := os.ReadFile(TokenPath())
	if err != nil || len(b) == 0 {
		return ""
	}
	t, err := unprotect(b)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(t))
}

// Session 换来的令牌。User 是接口原样返回的用户信息。
type Session struct {
	Token     string          `json:"token"`
	ExpiresAt string          `json:"expires_at"`
	User      json.RawMessage `json:"user"`
}

// optOutName 用户在软件里主动退出后放在软件自己数据目录里的标记：之后不再自动借盒子登录，直到手动登录一次。
const optOutName = "boxsso-off"

// OptOut 软件里点「退出登录」时调用。
func OptOut(appDataDir string) {
	_ = os.MkdirAll(appDataDir, 0700)
	_ = os.WriteFile(filepath.Join(appDataDir, optOutName), []byte("1"), 0600)
}

// OptIn 软件里手动登录成功后调用，恢复自动借盒子登录。
func OptIn(appDataDir string) { _ = os.Remove(filepath.Join(appDataDir, optOutName)) }

// OptedOut 是否主动退出过。
func OptedOut(appDataDir string) bool {
	_, err := os.Stat(filepath.Join(appDataDir, optOutName))
	return err == nil
}

// Handoff 盒子登录着就换一份 app 自己的令牌。盒子没登录返回 (nil, nil)。
// apiBase 如 https://zero.kj1001.top；app 是后台「XT盒子」里的标识（lockhelper、meshhelper、client、storaged）。
func Handoff(apiBase, app, userAgent, device string) (*Session, error) {
	box := BoxToken()
	if box == "" {
		return nil, nil
	}
	body, _ := json.Marshal(map[string]string{"app": app, "device_name": device})
	req, err := http.NewRequest("POST", strings.TrimRight(apiBase, "/")+"/api/box/handoff", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+box)
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r struct {
		OK      bool    `json:"ok"`
		Code    string  `json:"code"`
		Message string  `json:"message"`
		Data    Session `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("服务器返回异常（HTTP %d）", resp.StatusCode)
	}
	if !r.OK {
		if r.Code == "TOKEN_INVALID" {
			// 盒子的登录已失效，当作没登录
			return nil, nil
		}
		return nil, errors.New(r.Message)
	}
	if r.Data.Token == "" {
		return nil, errors.New("服务器没有返回令牌")
	}
	return &r.Data, nil
}
