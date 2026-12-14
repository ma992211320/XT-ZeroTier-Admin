package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"pinming-projects/internal/pmclient"
	"pinming-projects/internal/pmcloud"
	"pinming-projects/internal/scansync"
	"pinming-projects/internal/store"
)

// Restrict a local archive to the existing selection limit and a bounded disk budget.
const maxScanCloudZipBytes int64 = 50 << 30

func (a *App) DownloadScanCloudZip(share, rel, label string, ids []string) error {
	if len(ids) > store.MaxZipItems {
		return fmt.Errorf("一次最多打包 %d 项", store.MaxZipItems)
	}
	if clean, err := scansync.FolderPath(rel); err != nil || clean != rel {
		return errors.New("无效的扫描目录")
	}
	c := a.cloudClient()
	if c == nil {
		return errCloudIdentityMissing
	}
	page, err := c.ScanList(a.workerContext(), share, rel, "", "")
	if err != nil {
		return err
	}
	dir, err := a.pickSaveDir()
	if err != nil || dir == "" {
		return err
	}
	id := a.q.Add(pmclient.Task{Kind: "scancloudzip", Name: zipSaveName(label), ShareID: share, Category: rel, FileIDs: ids, CloudSnapshot: page.Snapshot, LocalPath: dir})
	if id == "" {
		return errors.New("此储存端下载队列已关闭")
	}
	return nil
}

type scanZipItem struct {
	name, id string
	meta     pmcloud.ScanItem
}

func scanZipList(ctx context.Context, c *pmcloud.Client, t pmclient.Task) ([]scanZipItem, error) {
	if t.CloudSnapshot == "" || len(t.FileIDs) > store.MaxZipItems {
		return nil, errors.New("无效的打包任务")
	}
	want := map[string]bool{}
	for _, id := range t.FileIDs {
		want[id] = true
	}
	type folder struct {
		path     string
		selected bool
	}
	dirs := []folder{{t.Category, len(want) == 0}}
	out := []scanZipItem{}
	var total int64
	visited := 0
	for len(dirs) > 0 {
		d := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		page, err := c.ScanList(ctx, t.ShareID, d.path, "", t.CloudSnapshot)
		if err != nil {
			return nil, err
		}
		entries, err := scanEntries(c, t.ShareID, d.path, page)
		if err != nil {
			return nil, err
		}
		visited += len(entries)
		if visited > 100000 {
			return nil, errors.New("选择范围过大，请分批打包")
		}
		for i, it := range entries {
			meta := page.Entries[i]
			if meta.Path != path.Join(d.path, it.Name) || strings.Count(meta.Path, "/") >= store.MaxScanDepth {
				return nil, errors.New("无效的云端扫描目录结构")
			}
			take := d.selected || want[it.ID]
			delete(want, it.ID)
			if it.IsDir && (take || len(want) > 0) {
				dirs = append(dirs, folder{meta.Path, take})
			}
			if !take {
				continue
			}
			if len(out) >= store.MaxZipItems || meta.Size < 0 || (!it.IsDir && meta.Size > maxScanCloudZipBytes-total) {
				return nil, fmt.Errorf("单次打包上限为 %d 项和 50 GiB，请分批下载", store.MaxZipItems)
			}
			if !it.IsDir {
				total += meta.Size
			}
			name := meta.Path
			if t.Category != "" {
				name = strings.TrimPrefix(name, t.Category+"/")
			}
			if it.IsDir {
				name += "/"
			}
			out = append(out, scanZipItem{name, it.ID, meta})
		}
	}
	if len(want) > 0 {
		return nil, errors.New("所选文件已变更，请重新选择版本")
	}
	return out, nil
}

func writeScanZip(ctx context.Context, c *pmcloud.Client, w io.Writer, items []scanZipItem, progress func(int64)) error {
	archive := zip.NewWriter(w)
	var done int64
	for _, i := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		h := &zip.FileHeader{Name: i.name, Method: zip.Store, Modified: time.Unix(i.meta.MTime, 0)}
		part, err := archive.CreateHeader(h)
		if err != nil {
			return err
		}
		if i.meta.IsDir {
			continue
		}
		resp, err := openScanResponse(ctx, c, i.id, "")
		if err != nil {
			return err
		}
		hash := sha256.New()
		n, err := io.Copy(io.MultiWriter(hash, part), io.LimitReader(resp.Body, i.meta.Size+1))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if n != i.meta.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), i.meta.SHA256) {
			return fmt.Errorf("文件 %s 校验失败", i.name)
		}
		done += n
		progress(done)
	}
	return archive.Close()
}

func (a *App) scanCloudZip(ctx context.Context, t pmclient.Task, report pmclient.ProgressFunc) error {
	c := a.cloudClient()
	if c == nil {
		return errCloudIdentityMissing
	}
	items, err := scanZipList(ctx, c, t)
	if err != nil {
		return err
	}
	var size int64
	for _, i := range items {
		if !i.meta.IsDir {
			size += i.meta.Size
		}
	}
	stage := pmclient.DownloadStagePath(t.LocalPath, t.Server, t.ID)
	if err = os.MkdirAll(filepath.Dir(stage), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(stage), "scan-*.zip.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = writeScanZip(ctx, c, f, items, func(done int64) {
		report(pmclient.Progress{ID: t.ID, Name: t.Name, Kind: "download", State: "running", Done: done, Total: size, Message: "云端打包下载"})
	})
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	dest, err := pmclient.CommitDownload(f.Name(), t.LocalPath, t.Name)
	if err != nil {
		return err
	}
	report(pmclient.Progress{ID: t.ID, Name: t.Name, Kind: "download", State: "done", Done: size, Total: size, LocalPath: dest})
	return nil
}
