package pmcloud

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

type ScanShare struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Download bool   `json:"download"`
	Snapshot string `json:"snapshot"`
	Binding  string `json:"source_identity"`
}

type ScanItem struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	IsDir  bool   `json:"is_dir"`
	MTime  int64  `json:"mtime"`
	Size   int64  `json:"size"`
	FileID int64  `json:"file_id"`
	SHA256 string `json:"sha256"`
}

type ScanPage struct {
	Entries  []ScanItem `json:"entries"`
	More     bool       `json:"has_more"`
	Snapshot string     `json:"snapshot"`
	Binding  string     `json:"source_identity"`
}

func (c *Client) ScanShares(ctx context.Context) ([]ScanShare, error) {
	var out struct {
		Shares []ScanShare `json:"shares"`
	}
	err := c.Call(ctx, "/api/desktop/pmcloud/scan/shares", c.with(nil), &out)
	return out.Shares, err
}

// Pin all pages to the same published directory, including an empty directory.
func (c *Client) ScanList(ctx context.Context, share, path, query, snapshot string) (ScanPage, error) {
	const limit = 200
	var out ScanPage
	for offset := 0; ; {
		in := c.with(map[string]any{"share_id": share, "path": path, "query": query, "offset": offset, "limit": limit})
		if snapshot != "" {
			in["snapshot"] = snapshot
		}
		var p ScanPage
		if err := c.Call(ctx, "/api/desktop/pmcloud/scan/list", in, &p); err != nil {
			return ScanPage{}, err
		}
		if p.Entries == nil || p.Snapshot == "" || (snapshot != "" && p.Snapshot != snapshot) || (offset > 0 && out.Binding != p.Binding) || len(p.Entries) > limit || (p.More && len(p.Entries) == 0) {
			return ScanPage{}, errors.New("云端扫描目录版本已变化或清单不完整，请刷新")
		}
		if offset == 0 {
			snapshot = p.Snapshot
			out.Snapshot = p.Snapshot
			out.Binding = p.Binding
			out.Entries = make([]ScanItem, 0, len(p.Entries))
		}
		out.Entries = append(out.Entries, p.Entries...)
		if !p.More {
			return out, nil
		}
		offset += len(p.Entries)
	}
}

func (c *Client) ScanDownloadRequest(ctx context.Context, fileID int64) (*http.Request, error) {
	req, err := c.DownloadRequest(ctx, fileID)
	if err == nil {
		req.URL.Path = strings.TrimSuffix(req.URL.Path, "/download") + "/scan/download"
	}
	return req, err
}
