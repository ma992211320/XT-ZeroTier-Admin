package meshclash

import (
	"context"
	"encoding/json"
	"fmt"

	"pinming-remote/internal/meshtraffic"
)

// Connections reads counters through the same authenticated, owner-checked
// transport used for core coordination. It never changes or closes a flow.
func (c *Client) Connections(ctx context.Context) (meshtraffic.Snapshot, error) {
	var raw struct {
		UploadTotal   *int64          `json:"uploadTotal"`
		DownloadTotal *int64          `json:"downloadTotal"`
		Connections   json.RawMessage `json:"connections"`
	}
	var snapshot meshtraffic.Snapshot
	if err := c.requestLimit(ctx, "GET", "/connections", nil, &raw, 8<<20); err != nil {
		return snapshot, err
	}
	if raw.UploadTotal == nil || raw.DownloadTotal == nil || len(raw.Connections) == 0 || *raw.UploadTotal < 0 || *raw.DownloadTotal < 0 {
		return snapshot, fmt.Errorf("程序流量数据不完整")
	}
	if err := json.Unmarshal(raw.Connections, &snapshot.Connections); err != nil {
		return snapshot, fmt.Errorf("程序连接数据无效")
	}
	snapshot.UploadTotal, snapshot.DownloadTotal = *raw.UploadTotal, *raw.DownloadTotal
	return snapshot, nil
}
