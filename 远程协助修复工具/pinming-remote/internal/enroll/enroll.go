// Package enroll 把本机 ZeroTier 节点登记到管理面板：POST /api/networks/{nwid}/enroll，
// 带协助端令牌，只上报「节点 ID + 使用人姓名」。
// 面板拿到后写进成员备注名，授权仍由管理员在面板点一下完成——工具不具备授权能力，
// 令牌万一泄露也进不了内网。
package enroll

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Result 登记结果。
type Result struct {
	Success    bool   `json:"success"`
	Code       string `json:"code"`
	NodeID     string `json:"node_id"`
	Name       string `json:"name"`
	NameSaved  bool   `json:"name_saved"`
	Authorized bool   `json:"authorized"`
	Message    string `json:"message"`
}

// ErrNotJoined 控制器还没看到这个节点（刚 join 完有几秒延迟），可稍后重试。
var ErrNotJoined = errors.New("控制器还没看到该节点，请稍等几秒后重试")

// Submit 上报节点与姓名。
func Submit(apiBase, token, nwid, nodeID, name string, timeout time.Duration) (*Result, error) {
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	nwid = strings.ToLower(strings.TrimSpace(nwid))
	nodeID = strings.ToLower(strings.TrimSpace(nodeID))
	name = strings.TrimSpace(name)
	switch {
	case apiBase == "" || token == "":
		return nil, errors.New("未配置面板地址或令牌，无法登记")
	case nwid == "":
		return nil, errors.New("未配置网络 ID，无法登记")
	case nodeID == "":
		return nil, errors.New("拿不到本机 ZeroTier 节点 ID，请先安装并启动 ZeroTier")
	case name == "":
		return nil, errors.New("请填写使用人姓名")
	}

	body, err := json.Marshal(map[string]string{"node_id": nodeID, "name": name})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, apiBase+"/api/networks/"+nwid+"/enroll", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r Result
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("HTTP %d，返回不是JSON", resp.StatusCode)
	}
	if !r.Success {
		if r.Code == "not_joined" {
			return nil, ErrNotJoined
		}
		msg := r.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, errors.New(msg)
	}
	return &r, nil
}
