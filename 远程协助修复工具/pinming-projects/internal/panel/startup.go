package panel

import (
	"net/http"
	"time"
)

// StoragedStartupStatus 不依赖项目库，服务初始化失败时也能上报。
type StoragedStartupStatus struct {
	Version string `json:"storage_version"`
	State   string `json:"state"`
	Stage   string `json:"stage"`
	Reason  string `json:"reason"`
}

func (c *Client) ReportStoragedStartup(installID, refreshToken string, status StoragedStartupStatus) error {
	client := *c
	client.http = &http.Client{
		Timeout:       min(c.Timeout, 5*time.Second),
		CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse },
	}
	_, err := client.do(http.MethodPost, "/api/desktop/software/startup-status", "", struct {
		InstallID    string `json:"install_id"`
		RefreshToken string `json:"refresh_token"`
		StoragedStartupStatus
	}{installID, refreshToken, status})
	return err
}
