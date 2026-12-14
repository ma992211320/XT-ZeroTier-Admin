package meshdesk

// 本站桌面端接口：登录、出口配置、选择出口、回报生效情况。令牌用 DPAPI 加密存在本机。

import (
	"net/http"
	"os"
	"path/filepath"
	"time"

	"pinming-remote/internal/access"
	"pinming-remote/internal/meshagent"
)

const apiBase = "https://zero.kj1001.top"

var httpClient = &http.Client{Timeout: 15 * time.Second, Transport: controlTransport()}

func dataDir() string   { return filepath.Join(os.Getenv("APPDATA"), "XTMeshHelper") }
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

// 接口客户端和数据结构与 Linux 版共用（internal/meshagent），这里起本地别名，窗口代码不用改。
type (
	meshRoute   = meshagent.Route
	meshExit    = meshagent.Exit
	meshNetwork = meshagent.Network
	meshQuota   = meshagent.Quota
	meshUsage   = meshagent.Usage
	meshConfig  = meshagent.Config
)

var isCode = meshagent.IsCode

func apiClient() *meshagent.Client {
	return &meshagent.Client{Base: apiBase, UserAgent: "XTMeshHelper/" + AppVersion, HTTP: httpClient}
}

// call 发请求并把 data 解到 out。token 为空时不带 Authorization。
func call(method, path, token string, body, out any) error {
	return apiClient().Call(method, path, token, body, out)
}

type apiUser struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Role     string `json:"role"`
}

func fetchConfig(token, node string, networks []string) (meshConfig, error) {
	return apiClient().FetchConfig(token, node, networks, nil)
}

func chooseExit(token, node, networkID string, exitID int) error {
	return apiClient().Choose(token, node, networkID, exitID)
}

func deviceName() string {
	name, _ := os.Hostname()
	if name == "" {
		name = "Windows 电脑"
	}
	return name
}
