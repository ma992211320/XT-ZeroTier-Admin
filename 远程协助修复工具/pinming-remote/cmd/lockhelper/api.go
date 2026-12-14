package main

// 本站桌面端接口：登录、租用状态、购买、兑换充值码。令牌用 DPAPI 加密存在本机。

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pinming-remote/internal/access"
)

const (
	apiBase     = "https://zero.kj1001.top"
	lockNetwork = "1111111111000001"
	lockHost    = "192.168.42.41"
	lockPort    = 7800
)

var httpClient = &http.Client{Timeout: 20 * time.Second}

func dataDir() string   { return filepath.Join(os.Getenv("APPDATA"), "XTLockHelper") }
func tokenPath() string { return filepath.Join(dataDir(), "token.bin") }

func saveToken(token string) error {
	b, err := access.Protect([]byte(token))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir(), 0700); err != nil {
		return err
	}
	return os.WriteFile(tokenPath(), b, 0600)
}

// deviceSecret 本机安装身份（64 位十六进制），激活码按它把设备绑定到账号；DPAPI 加密保存。
func deviceSecret() (string, error) {
	path := filepath.Join(dataDir(), "device.bin")
	if b, err := os.ReadFile(path); err == nil {
		if t, err := access.Unprotect(b); err == nil && len(t) == 64 {
			return string(t), nil
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	secret := fmt.Sprintf("%x", raw)
	b, err := access.Protect([]byte(secret))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dataDir(), 0700); err != nil {
		return "", err
	}
	return secret, os.WriteFile(path, b, 0600)
}

func loadToken() string {
	b, err := os.ReadFile(tokenPath())
	if err != nil {
		return ""
	}
	t, err := access.Unprotect(b)
	if err != nil {
		return ""
	}
	return string(t)
}

// apiError 接口返回的业务错误；Code 如 TOKEN_INVALID、BALANCE_INSUFFICIENT。
type apiError struct {
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Message }

func isCode(err error, code string) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Code == code
}

// call 发请求并把 data 解到 out。token 为空时不带 Authorization。
func call(method, path, token string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, apiBase+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "XTLockHelper/"+AppVersion)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return errors.New("连不上服务器，请检查网络：" + err.Error())
	}
	defer resp.Body.Close()
	var r struct {
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return fmt.Errorf("服务器返回异常（HTTP %d）", resp.StatusCode)
	}
	if !r.OK {
		if r.Message == "" {
			r.Message = "操作失败"
		}
		return &apiError{Code: r.Code, Message: r.Message}
	}
	if out != nil && len(r.Data) > 0 {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}

type apiUser struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Balance  string `json:"balance"`
}

type lockProduct struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Price        string `json:"price"`
	DurationDays int    `json:"duration_days"`
}

// lockLease 账号租期：时间记在账号上，同一时间只授权绑定的一台电脑。
// Bound：this 本机 / other 另一台电脑 / none 还没绑定。
type lockLease struct {
	Bound           string `json:"bound"`
	BoundDeviceName string `json:"bound_device_name"`
	ExpiryAt        string `json:"expiry_at"`
	SecondsLeft     int64  `json:"seconds_left"`
	Active          bool   `json:"active"`
	CanSwitch       bool   `json:"can_switch"`
	SwitchDays      int    `json:"switch_days"`
	// Permanent 网络管理里永久授权（网络所属用户或成员没设到期）；Source：owner / member / lease
	Permanent bool   `json:"permanent"`
	Source    string `json:"source"`
	// Member 会员（Source=membership）：每月自动放行、最多登记几台电脑、同一时间一台
	Member *lockMember `json:"member,omitempty"`
}

// lockMember 会员网络锁。State：ok / device_limit（登记已满，要先解绑一台）/ month_used（本月时长用完）。
type lockMember struct {
	Tier           string         `json:"tier"`
	Name           string         `json:"name"`
	ExpiresAt      string         `json:"expires_at"`
	State          string         `json:"state"`
	MonthDays      int            `json:"month_days"`
	MonthStartedAt string         `json:"month_started_at"`
	DeviceLimit    int            `json:"device_limit"`
	Devices        []memberDevice `json:"devices"`
}

type memberDevice struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	This       bool   `json:"this"`
	Active     bool   `json:"active"`
	LastSeenAt string `json:"last_seen_at"`
}

type lockStatus struct {
	Balance string       `json:"balance"`
	Product *lockProduct `json:"product"`
	Lease   lockLease    `json:"lease"`
}

// deviceBody 本机身份：设备密钥（换绑按它认电脑）+ ZeroTier 地址（可空）。
func deviceBody(node string) (map[string]string, error) {
	secret, err := deviceSecret()
	if err != nil {
		return nil, errors.New("生成本机身份失败：" + err.Error())
	}
	return map[string]string{"node_id": node, "device_secret": secret, "device_name": deviceName()}, nil
}

// fetchLease 查账号租期；账号还没绑电脑或已到期时，服务器会顺手绑定本机（不扣时间）。
// peek=true 只查不绑（后台检查用）。
func fetchLease(token, node string, peek bool) (lockStatus, error) {
	var s lockStatus
	body, err := deviceBody(node)
	if err != nil {
		return s, err
	}
	if peek {
		body["peek"] = "1"
	}
	err = call("POST", "/api/desktop/lock/lease", token, body, &s)
	return s, err
}

// switchLease 用户确认后把账号换到本机：扣 3 天，旧电脑撤权。
func switchLease(token, node string) error {
	body, err := deviceBody(node)
	if err != nil {
		return err
	}
	return call("POST", "/api/desktop/lock/switch", token, body, nil)
}

// unbindLease 会员解绑一台登记的电脑（登记满了要先解绑才能在本机用）。
func unbindLease(token, node string, deviceID int) error {
	body, err := deviceBody(node)
	if err != nil {
		return err
	}
	req := map[string]any{"device_id": deviceID}
	for k, v := range body {
		req[k] = v
	}
	return call("POST", "/api/desktop/lock/unbind", token, req, nil)
}

// requestID 购买幂等键（UUID v4 格式，接口要求）。
func requestID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func deviceName() string {
	h, _ := os.Hostname()
	return strings.TrimSpace("XT网络锁助手 " + h)
}
