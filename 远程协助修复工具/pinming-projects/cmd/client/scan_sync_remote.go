package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/proto"
	"pinming-projects/internal/scansync"
	"pinming-projects/internal/store"
)

const (
	scanSyncListTimeout = 3 * time.Minute
	scanSyncReadTimeout = 90 * time.Second
)

type scanSyncClient interface {
	ScanSyncListCtx(context.Context, string, string) (proto.ScanSyncListing, error)
	ScanListMetadataCtx(context.Context, string, string) ([]proto.ScanEntry, error)
	OpenDownload(context.Context, string) (io.ReadCloser, int64, error)
}

type scanSyncRemote struct {
	client  scanSyncClient
	shareID string
}

func (r scanSyncRemote) Snapshot(ctx context.Context, cfg scansync.Config) (scansync.Snapshot, error) {
	var snapshot scansync.Snapshot
	if !cfg.ShouldVisit("") {
		return snapshot, nil
	}
	listStrict := func(folder string) (proto.ScanSyncListing, error) {
		call, cancel := context.WithTimeout(ctx, scanSyncListTimeout)
		defer cancel()
		return r.client.ScanSyncListCtx(call, r.shareID, folder)
	}
	listLegacy := func(folder string) ([]proto.ScanEntry, error) {
		call, cancel := context.WithTimeout(ctx, scanSyncListTimeout)
		defer cancel()
		return r.client.ScanListMetadataCtx(call, r.shareID, folder)
	}
	root, err := listStrict("")
	if errors.Is(err, pmclient.ErrScanSyncUnsupported) {
		root.Entries, err = listLegacy("")
	} else if err == nil {
		snapshot.AllowDeletes = true
		snapshot.Binding = root.Binding
	}
	if err != nil {
		return scansync.Snapshot{}, fmt.Errorf("读取共享根目录失败：%w", err)
	}
	list := listLegacy
	if snapshot.AllowDeletes {
		list = func(folder string) ([]proto.ScanEntry, error) {
			dir, err := listStrict(folder)
			if err != nil {
				return nil, err
			}
			if dir.Binding != root.Binding {
				return nil, fmt.Errorf("储存端已更换扫描共享目录，请稍后重试")
			}
			return dir.Entries, nil
		}
	}
	// Start at the share root even for a single selected file or folder. Absence
	// is only inferred from the parent's successful listing.
	type visit struct {
		path  string
		depth int
	}
	pending := []visit{{}}
	multiLayer := false
	for len(pending) > 0 {
		if err := ctx.Err(); err != nil {
			return scansync.Snapshot{}, err
		}
		folder := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		entries := root.Entries
		if folder.path != "" {
			multiLayer = true
			entries, err = list(folder.path)
			if err != nil {
				return scansync.Snapshot{}, fmt.Errorf("读取同步目录「%s」失败：%w", folder.path, err)
			}
		}
		if entries == nil {
			return scansync.Snapshot{}, fmt.Errorf("储存端返回了不完整的扫描清单")
		}
		enabled := cfg.Enabled(folder.path)
		if enabled && folder.path != "" {
			snapshot.Dirs = append(snapshot.Dirs, folder.path)
		}
		seen := make(map[string]bool, len(entries))
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return scansync.Snapshot{}, err
			}
			if entry.Name == "" || strings.ContainsAny(entry.Name, `/\`) {
				return scansync.Snapshot{}, fmt.Errorf("储存端清单含有无效的扫描条目")
			}
			key := strings.ToLower(entry.Name)
			if seen[key] {
				return scansync.Snapshot{}, fmt.Errorf("扫描目录含有仅大小写不同的条目「%s」", entry.Name)
			}
			seen[key] = true
			rel := entry.Name
			if folder.path != "" {
				rel = folder.path + "/" + entry.Name
			}
			if entry.IsDir && !cfg.ShouldVisit(rel) || !entry.IsDir && !cfg.FileEnabled(rel) {
				continue
			}
			if clean, err := scansync.FolderPath(rel); err != nil || clean != rel {
				return scansync.Snapshot{}, fmt.Errorf("无法同步扫描条目「%s」", rel)
			}
			if folder.depth >= store.MaxScanDepth {
				return scansync.Snapshot{}, fmt.Errorf("扫描条目「%s」超过储存端允许的目录深度", rel)
			}
			idShare, idPath, ok := store.DecodeScanID(entry.ID)
			if !ok || idShare != r.shareID || idPath != rel {
				return scansync.Snapshot{}, fmt.Errorf("储存端返回了无效的扫描条目标识「%s」", rel)
			}
			if entry.IsDir {
				pending = append(pending, visit{path: rel, depth: folder.depth + 1})
				continue
			}
			if entry.Size < 0 || entry.ModTime == "" {
				return scansync.Snapshot{}, fmt.Errorf("储存端返回了无效的扫描文件属性「%s」", rel)
			}
			snapshot.Files = append(snapshot.Files, scansync.Entry{
				Path: rel, ID: entry.ID, ModifiedAt: entry.ModTime, Size: entry.Size,
			})
		}
	}
	if snapshot.AllowDeletes && multiLayer {
		// Reconfirm access to the same binding after reading descendant lists.
		if _, err := list(""); err != nil {
			return scansync.Snapshot{}, fmt.Errorf("再次确认共享根目录失败：%w", err)
		}
	}
	return snapshot, nil
}

func (r scanSyncRemote) OpenDownload(ctx context.Context, fileID string) (io.ReadCloser, int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(scanSyncReadTimeout, cancel)
	body, size, err := r.client.OpenDownload(ctx, fileID)
	if err != nil {
		timer.Stop()
		cancel()
		var failure *pmclient.DownloadError
		if errors.As(err, &failure) {
			switch status := failure.Status; {
			case status == 0, status == http.StatusUnauthorized, status == http.StatusForbidden,
				status == http.StatusRequestTimeout, status == http.StatusTooManyRequests, status >= http.StatusInternalServerError:
				return nil, 0, fmt.Errorf("%w：%w", scansync.ErrSourceUnavailable, err)
			}
		}
		return nil, 0, err
	}
	timer.Reset(scanSyncReadTimeout)
	return &scanSyncDownload{ReadCloser: body, timer: timer, cancel: cancel}, size, nil
}

type scanSyncDownload struct {
	io.ReadCloser
	timer  *time.Timer
	cancel context.CancelFunc
}

func (d *scanSyncDownload) Read(p []byte) (int, error) {
	n, err := d.ReadCloser.Read(p)
	if n > 0 {
		d.timer.Reset(scanSyncReadTimeout)
	}
	if err != nil && err != io.EOF {
		err = fmt.Errorf("%w：%w", scansync.ErrSourceUnavailable, err)
	}
	return n, err
}

func (d *scanSyncDownload) Close() error {
	d.timer.Stop()
	d.cancel()
	return d.ReadCloser.Close()
}
