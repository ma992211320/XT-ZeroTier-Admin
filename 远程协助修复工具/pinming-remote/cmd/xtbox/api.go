package main

// 本站接口：登录、软件清单、带令牌下载安装包。盒子令牌由 internal/boxsso 保存，别的 XT 软件借它登录。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const apiBase = "https://zero.kj1001.top"

var httpClient = &http.Client{Timeout: 20 * time.Second}

func dataDir() string { return filepath.Join(os.Getenv("APPDATA"), "XTBox") }

type apiError struct {
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Message }

func isCode(err error, code string) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Code == code
}

func userAgent() string { return "XTBox/" + AppVersion }

var websiteSelector = regexp.MustCompile(`^(?:(?:t|need|app)=[a-z0-9_-]{1,32}&?)+$`)

// Use the same allowed destinations as the website's one-time login route.
func websiteDestination(next string) string {
	destination, err := url.ParseRequestURI(next)
	if err != nil || strings.Contains(next, "//") || destination.RawPath != "" ||
		(destination.RawQuery != "" && !websiteSelector.MatchString(destination.RawQuery)) {
		return ""
	}
	switch destination.Path {
	case "/user/dashboard", "/user/platform-mall", "/user/storaged-license", "/user/recharge-code",
		"/user/orders", "/user/networks", "/user/profile", "/user/membership", "/membership":
		return next
	default:
		return ""
	}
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
	req.Header.Set("User-Agent", userAgent())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return errors.New("连不上服务器，请检查网络")
	}
	defer resp.Body.Close()
	var r struct {
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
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
}

type catalogResp struct {
	LoggedIn    bool         `json:"logged_in"`
	User        *apiUser     `json:"user"`
	Apps        []catalogApp `json:"apps"`
	ManagedApps []catalogApp `json:"managed_apps"`
}

func catalogPathFor(token string) string {
	sum := sha256.Sum256([]byte(token))
	return filepath.Join(dataDir(), "catalog-"+hex.EncodeToString(sum[:12])+".json")
}

// fetchCatalog 拉清单并存一份，断网时用上次的（只能打开、卸载，不能装）。
func fetchCatalog(token string) (*catalogResp, bool, error) {
	var r catalogResp
	err := call("GET", "/api/box/catalog", token, nil, &r)
	if err == nil {
		if b, e := json.Marshal(r); e == nil {
			_ = os.MkdirAll(dataDir(), 0700)
			_ = os.WriteFile(catalogPathFor(token), b, 0600)
		}
		return &r, false, nil
	}
	if isCode(err, "TOKEN_INVALID") {
		return nil, false, err
	}
	b, e := os.ReadFile(catalogPathFor(token))
	if e != nil || json.Unmarshal(b, &r) != nil {
		return nil, false, err
	}
	r.Apps = append(r.Apps, r.ManagedApps...)
	r.ManagedApps = nil
	for i := range r.Apps {
		// 旧清单里的下载地址不用了：断网也下不了
		for _, p := range []*pkgInfo{r.Apps[i].Stable, r.Apps[i].Beta} {
			if p == nil {
				continue
			}
			p.URL = ""
			for j := range p.History {
				p.History[j].URL = ""
			}
		}
	}
	return &r, true, nil
}

// download 带令牌下载安装包到缓存目录，边下边算 sha256，对不上就删掉。
func download(dir, token string, app catalogApp, p *pkgInfo, progress func(done, total int64)) (string, error) {
	if p == nil || p.URL == "" || p.SHA256 == "" {
		return "", errors.New("没有下载权限或暂无安装包")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("无法使用下载目录 %s：%w。请在设置中选择可写目录", dir, err)
	}
	req, err := http.NewRequest("GET", apiBase+p.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Transport: httpClient.Transport, Timeout: 30 * time.Minute}).Do(req)
	if err != nil {
		return "", errors.New("下载失败，请检查网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var r struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&r)
		if r.Message != "" {
			return "", errors.New(r.Message)
		}
		return "", fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}
	ext := ".exe"
	if app.Kind == "msi" {
		ext = ".msi"
	}
	f, err := os.CreateTemp(dir, safeName(app.Key)+"-"+safeName(p.Version)+"-*"+ext+".part")
	if err != nil {
		return "", fmt.Errorf("无法写入下载目录 %s：%w。请在设置中选择可写目录", dir, err)
	}
	tmp := f.Name()
	final := strings.TrimSuffix(tmp, ".part")
	defer os.Remove(tmp)
	total := resp.ContentLength
	if total <= 0 {
		total = p.Size
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 256*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return "", werr
			}
			h.Write(buf[:n])
			done += int64(n)
			progress(done, total)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return "", errors.New("下载中断，请重试")
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), p.SHA256) {
		return "", errors.New("安装包校验失败（下载损坏或被篡改），已丢弃，请重试")
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	return final, nil
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

// settings 本机记住的选择：每个软件用正式版还是测试版。
type settings struct {
	DownloadDir string            `json:"downloadDir,omitempty"`
	InstallDir  string            `json:"installDir,omitempty"`
	Channels    map[string]string `json:"channels"`
	// DupKept 装了两个版本、用户选了「保留」的软件 → 当时的版本组合（DupView.Sig）
	DupKept map[string]string `json:"dupKept"`
	// PortableKept 绿色版自启、用户选了「保留」的软件 → 当时的绿色版路径（PortableView.Sig）
	PortableKept map[string]string `json:"portableKept"`
}

func settingsPath() string { return filepath.Join(dataDir(), "settings.json") }

var settingsMu sync.Mutex

func loadSettings() settings {
	var s settings
	if b, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Channels == nil {
		s.Channels = map[string]string{}
	}
	if s.DupKept == nil {
		s.DupKept = map[string]string{}
	}
	if s.PortableKept == nil {
		s.PortableKept = map[string]string{}
	}
	return s
}

func changeSettings(change func(*settings)) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s := loadSettings()
	change(&s)
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := os.MkdirAll(dataDir(), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dataDir(), "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(b)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), settingsPath())
}
