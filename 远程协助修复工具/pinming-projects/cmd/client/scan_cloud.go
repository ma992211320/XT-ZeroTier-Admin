package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/scansync"
	"pinming-projects/internal/store"
)

const scanCloudPrefix = "scan-cloud:"

type scanCloudFile struct {
	id, size int64
	hash     string
}

func isScanCloudID(id string) bool { return strings.HasPrefix(id, scanCloudPrefix) }
func scanCloudID(c *pmcloud.Client, it pmcloud.ScanItem) string {
	scope := sha256.Sum256([]byte(c.InstallID + "\x00" + c.DeviceID))
	return fmt.Sprintf("%s%x:%d:%d:%s", scanCloudPrefix, scope[:], it.FileID, it.Size, strings.ToLower(it.SHA256))
}
func decodeScanCloud(c *pmcloud.Client, key string) (scanCloudFile, error) {
	var f scanCloudFile
	if c == nil {
		return f, errCloudIdentityMissing
	}
	parts := strings.Split(strings.TrimPrefix(key, scanCloudPrefix), ":")
	scope := sha256.Sum256([]byte(c.InstallID + "\x00" + c.DeviceID))
	if !isScanCloudID(key) || len(parts) != 4 || parts[0] != hex.EncodeToString(scope[:]) {
		return f, errors.New("云文件不属于当前储存端或设备")
	}
	id, e1 := strconv.ParseInt(parts[1], 10, 64)
	size, e2 := strconv.ParseInt(parts[2], 10, 64)
	sum, e3 := hex.DecodeString(parts[3])
	if e1 != nil || id <= 0 || e2 != nil || size < 0 || e3 != nil || len(sum) != sha256.Size {
		return f, errors.New("无效的云端文件版本")
	}
	return scanCloudFile{id: id, size: size, hash: parts[3]}, nil
}

// The ordinary route probe already tries the known LAN and ZeroTier routes.
// Only a confirmed transport outage enables cloud browsing; an auth error never does.
func (a *App) scanCloudRoute() bool {
	if a.cli == nil {
		return false
	}
	key := a.cli.ServerKey()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.storageProbe.key == key && a.storageProbe.offline && !a.connOK
}

func scanShares(ctx context.Context, c *pmcloud.Client) ([]proto.Share, error) {
	if c == nil {
		return nil, errCloudIdentityMissing
	}
	entries, err := c.ScanShares(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]proto.Share, 0, len(entries))
	for _, s := range entries {
		if s.Download && s.ID != "" && s.Snapshot != "" {
			out = append(out, proto.Share{ID: s.ID, Name: s.Name, Kind: "scan", CanDownload: true})
		}
	}
	return out, nil
}

func (a *App) scanCloudShares(ctx context.Context) ([]proto.Share, error) {
	return scanShares(ctx, a.cloudClient())
}

// A definitive denial invalidates a previous directory. Transport failures keep
// the local WebDAV listener alive; each new cloud read still authenticates.
func scanCloudAccessDenied(err error) bool {
	if errors.Is(err, errCloudIdentityMissing) || errors.Is(err, os.ErrPermission) {
		return true
	}
	var cloudErr *pmcloud.Error
	if !errors.As(err, &cloudErr) {
		return false
	}
	switch cloudErr.Code {
	case "FORBIDDEN", "TOKEN_INVALID", "CLOUD_OFF":
		return true
	}
	return cloudErr.HTTP == http.StatusUnauthorized || cloudErr.HTTP == http.StatusForbidden
}

func (a *App) ScanCloudShares() ([]proto.Share, error) {
	if !a.scanCloudRoute() {
		return nil, errors.New("当前未使用云端扫描共享")
	}
	shares, err := a.scanCloudShares(a.workerContext())
	if scanCloudAccessDenied(err) {
		return []proto.Share{}, nil
	}
	return shares, err
}

func scanEntries(c *pmcloud.Client, share, base string, p pmcloud.ScanPage) ([]proto.ScanEntry, error) {
	out := make([]proto.ScanEntry, 0, len(p.Entries))
	for _, it := range p.Entries {
		clean, err := scansync.FolderPath(it.Path)
		if err != nil || clean != it.Path || clean == "" || path.Base(clean) != it.Name || base != "" && !strings.HasPrefix(clean, base+"/") {
			return nil, errors.New("云端返回了无效的扫描文件路径")
		}
		parent := path.Dir(clean)
		if parent == "." || parent == base {
			parent = ""
		} else if base != "" {
			parent = strings.TrimPrefix(parent, base+"/")
		}
		id := store.EncodeScanID(share, clean)
		if !it.IsDir {
			id = scanCloudID(c, it)
			if _, err := decodeScanCloud(c, id); err != nil {
				return nil, err
			}
		}
		out = append(out, proto.ScanEntry{ID: id, Name: it.Name, IsDir: it.IsDir, Size: it.Size, ModTime: time.Unix(it.MTime, 0).Local().Format(store.TimeFormat), RelPath: parent})
	}
	return out, nil
}
func (a *App) scanCloudList(ctx context.Context, share, rel, q string) ([]proto.ScanEntry, error) {
	c := a.cloudClient()
	if c == nil {
		return nil, errCloudIdentityMissing
	}
	p, err := c.ScanList(ctx, share, rel, q, "")
	if err != nil {
		return nil, err
	}
	return scanEntries(c, share, rel, p)
}
func (a *App) scanCloudSearch(ctx context.Context, query string) (proto.CatalogResp, error) {
	out := proto.CatalogResp{Items: []proto.CatalogItem{}}
	c := a.cloudClient()
	shares, err := scanShares(ctx, c)
	if err != nil {
		return out, err
	}
	if strings.TrimSpace(query) == "" {
		return out, nil
	}
	for _, s := range shares {
		p, err := c.ScanList(ctx, s.ID, "", query, "")
		if err != nil {
			return proto.CatalogResp{}, err
		}
		items, err := scanEntries(c, s.ID, "", p)
		if err != nil {
			return proto.CatalogResp{}, err
		}
		for _, it := range items {
			out.Items = append(out.Items, proto.CatalogItem{Kind: "scan", ShareID: s.ID, ShareName: s.Name, Name: it.Name, IsDir: it.IsDir, Rel: it.RelPath, FileID: it.ID})
		}
	}
	return out, nil
}

func openScanResponse(ctx context.Context, c *pmcloud.Client, id, byteRange string) (*http.Response, error) {
	f, err := decodeScanCloud(c, id)
	if err != nil {
		return nil, err
	}
	req, err := c.ScanDownloadRequest(ctx, f.id)
	if err != nil {
		return nil, err
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	// The gateway can serve large objects. The request context owns its lifetime.
	h := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if c.HTTP != nil {
		h.Transport = c.HTTP.Transport
	}
	resp, err := h.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusForbidden, http.StatusUnauthorized:
			return nil, fmt.Errorf("无权下载此扫描文件：%w", os.ErrPermission)
		case http.StatusGone, http.StatusNotFound:
			return nil, fmt.Errorf("扫描云文件已移除：%w", os.ErrNotExist)
		}
		return nil, fmt.Errorf("扫描云端文件不可下载（HTTP %d），请刷新权限与目录", resp.StatusCode)
	}
	if byteRange == "" && (resp.StatusCode != http.StatusOK || resp.ContentLength >= 0 && resp.ContentLength != f.size) {
		resp.Body.Close()
		return nil, errors.New("云端文件版本与清单不符")
	}
	return resp, nil
}
func (a *App) openScanCloud(ctx context.Context, id, byteRange string) (*http.Response, error) {
	return openScanResponse(ctx, a.cloudClient(), id, byteRange)
}

// One synchronization pass pins both the published snapshot and the device client.
type cloudScanSource struct {
	client *pmcloud.Client
	share  string
}

func (s cloudScanSource) Snapshot(ctx context.Context, cfg scansync.Config) (scansync.Snapshot, error) {
	root, err := s.client.ScanList(ctx, s.share, "", "", "")
	if err != nil {
		return scansync.Snapshot{}, err
	}
	if root.Binding == "" {
		return scansync.Snapshot{}, errors.New("云端缺少共享目录身份，已保留本机文件")
	}
	out := scansync.Snapshot{Binding: root.Binding}
	dirs := []string{""}
	for len(dirs) > 0 {
		d := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		p := root
		if d != "" {
			p, err = s.client.ScanList(ctx, s.share, d, "", root.Snapshot)
			if err != nil {
				return scansync.Snapshot{}, err
			}
		}
		if p.Binding != root.Binding {
			return scansync.Snapshot{}, errors.New("扫描共享目录已更换")
		}
		items, err := scanEntries(s.client, s.share, d, p)
		if err != nil {
			return scansync.Snapshot{}, err
		}
		for i, it := range items {
			full := p.Entries[i].Path
			if full != path.Join(d, it.Name) {
				return scansync.Snapshot{}, errors.New("云端目录层级不完整")
			}
			if it.IsDir {
				if cfg.ShouldVisit(full) {
					dirs = append(dirs, full)
					if cfg.Enabled(full) {
						out.Dirs = append(out.Dirs, full)
					}
				}
			} else if cfg.FileEnabled(full) {
				out.Files = append(out.Files, scansync.Entry{ID: it.ID, Path: full, Size: it.Size, ModifiedAt: time.Unix(p.Entries[i].MTime, 0).UTC().Format(time.RFC3339Nano), SHA256: p.Entries[i].SHA256})
			}
		}
	}
	return out, nil
}
func (s cloudScanSource) OpenDownload(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	r, err := openScanResponse(ctx, s.client, id, "")
	if err != nil {
		return nil, 0, fmt.Errorf("%w：%w", scansync.ErrSourceUnavailable, err)
	}
	return r.Body, r.ContentLength, nil
}

func (a *App) ScanCloudBrowse(share, rel, q string) ([]proto.ScanEntry, error) {
	return a.scanCloudList(a.workerContext(), share, rel, strings.TrimSpace(q))
}
func (a *App) ScanCloudFind(query string, refresh bool) (proto.CatalogResp, error) {
	return a.scanCloudSearch(a.workerContext(), query)
}
func (a *App) DownloadScanCloudFiles(ids, names []string) (int, error) {
	for _, id := range ids {
		if !isScanCloudID(id) {
			return 0, errors.New("需要已验证的云文件")
		}
	}
	return a.DownloadFiles(ids, names)
}
