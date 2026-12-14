package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"pinming-projects/internal/proto"
)

// adminClient 设置界面用它跟本机服务说话。
// 走 127.0.0.1 + 管理员令牌，令牌来自 ProgramData 里那份只有管理员可读的引导配置。
type adminClient struct {
	base  string
	token string
	http  *http.Client
}

func newAdminClient(bs *Bootstrap) *adminClient {
	return &adminClient{
		base:  "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(bs.APIPort)),
		token: bs.AdminToken,
		// 打包下载之类的慢操作不走这里，60 秒足够
		http: &http.Client{Timeout: 60 * time.Second},
	}
}

// call 发一次请求并把 Data 解到 out。服务没起来时给出可操作的提示。
func (c *adminClient) call(method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连不上储存端服务（%s）。请确认服务已安装并正在运行", c.base)
	}
	defer resp.Body.Close()

	var env proto.Resp
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("服务返回异常（HTTP %d）", resp.StatusCode)
	}
	if !env.Success {
		return fmt.Errorf("%s", env.Message)
	}
	if out == nil {
		return nil
	}
	b, err := json.Marshal(env.Data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (c *adminClient) get(path string, out any) error {
	return c.call(http.MethodGet, path, nil, out)
}

func (c *adminClient) post(path string, body, out any) error {
	return c.call(http.MethodPost, path, body, out)
}

func (c *adminClient) postTimeout(path string, body, out any, d time.Duration) error {
	old := c.http.Timeout
	c.http.Timeout = d
	defer func() { c.http.Timeout = old }()
	return c.call(http.MethodPost, path, body, out)
}

func (c *adminClient) del(path string) error {
	return c.call(http.MethodDelete, path, nil, nil)
}

// alive 使用轻量的鉴权接口探活，避免完整状态中的 Defender 查询拖慢启动检查。
func (c *adminClient) alive() bool {
	return c.get("/api/admin/settings", nil) == nil
}

func q(v string) string { return url.QueryEscape(v) }
