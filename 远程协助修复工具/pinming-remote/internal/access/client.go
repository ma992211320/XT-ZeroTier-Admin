// Package access implements the assist-only account and activation protocol.
package access

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Settings struct {
	NetworkID string `json:"network_id"`
	LockHost  string `json:"lock_host"`
	LockPort  int    `json:"lock_port"`
}
type Status struct {
	NodeID     string   `json:"node_id"`
	UserType   string   `json:"user_type"`
	AccessType string   `json:"access_type"`
	Valid      bool     `json:"valid"`
	ExpiresAt  string   `json:"expires_at"`
	State      string   `json:"state"`
	DeviceID   int      `json:"device_id"`
	Settings   Settings `json:"settings"`
}
type Login struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	UserType string `json:"user_type"`
}
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func (c Client) Call(action string, body any, result any) error {
	u, err := url.Parse(c.Base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("授权服务必须使用 HTTPS")
	}
	var raw io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		raw = bytes.NewReader(b)
	}
	method := "POST"
	if action == "bootstrap" {
		method = "GET"
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.Base, "/")+"/api/assist/access/"+action, raw)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接授权服务，请检查网络后重试：%w", err)
	}
	defer resp.Body.Close()
	var envelope struct {
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("授权服务返回异常，请稍后重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !envelope.OK {
		return &Error{envelope.Code, envelope.Message}
	}
	if result != nil {
		return json.Unmarshal(envelope.Data, result)
	}
	return nil
}
