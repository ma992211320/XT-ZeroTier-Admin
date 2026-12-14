package pmclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"pinming-projects/internal/proto"
)

// ErrScanSyncUnsupported means the storage service predates the strict listing API.
var ErrScanSyncUnsupported = errors.New("储存端版本不支持确认扫描共享的删除")

// ScanSyncListCtx gets a complete, authenticated scan directory listing.
func (c *Client) ScanSyncListCtx(ctx context.Context, shareID, rel string) (proto.ScanSyncListing, error) {
	var out proto.ScanSyncListing
	if !c.Configured() {
		return out, fmt.Errorf("还没连接储存端")
	}
	params := url.Values{"shareId": {shareID}, "path": {rel}}
	req, err := c.newReq(http.MethodGet, "/api/scan/sync-list?"+params.Encode(), nil)
	if err != nil {
		return out, err
	}
	resp, err := c.slow.Do(req.WithContext(ctx))
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, fmt.Errorf("连不上储存端：%s", netHint(err))
	}
	defer resp.Body.Close()
	if (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed) &&
		strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		return out, ErrScanSyncUnsupported
	}
	var env struct {
		Success bool                   `json:"success"`
		Message string                 `json:"message"`
		Data    *proto.ScanSyncListing `json:"data"`
	}
	decoder := json.NewDecoder(resp.Body)
	// Verify the complete response, including the gzip trailer when present.
	if err := decoder.Decode(&env); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return out, fmt.Errorf("储存端返回了不完整的扫描清单（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK || !env.Success {
		if env.Message != "" {
			return out, errors.New(env.Message)
		}
		return out, fmt.Errorf("无法读取扫描清单（HTTP %d）", resp.StatusCode)
	}
	if env.Data == nil || env.Data.Binding == "" || env.Data.Entries == nil {
		return out, fmt.Errorf("储存端返回了不完整的扫描清单")
	}
	return *env.Data, nil
}
