package pmclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"pinming-projects/internal/proto"
)

// DriveList 远端网盘清单。
func (c *Client) DriveList() (proto.DriveListResp, error) {
	var out proto.DriveListResp
	err := c.call(http.MethodGet, "/api/drive/list", nil, &out)
	if out.Files == nil {
		out.Files = []proto.DriveFile{}
	}
	if out.Locks == nil {
		out.Locks = []proto.DriveLock{}
	}
	return out, err
}

// DriveMkdir 在网盘建相对目录。
func (c *Client) DriveMkdir(path string) error {
	return c.call(http.MethodPost, "/api/drive/mkdir", proto.DrivePathReq{Path: path}, nil)
}

// DriveDelete 远端文件或文件夹进网盘回收站。
func (c *Client) DriveDelete(path string) error {
	return c.call(http.MethodPost, "/api/drive/delete", proto.DrivePathReq{Path: path}, nil)
}

// DriveLock 占锁。
func (c *Client) DriveLock(path string) (proto.DriveLock, error) {
	var out proto.DriveLock
	err := c.call(http.MethodPost, "/api/drive/lock", proto.DrivePathReq{Path: path}, &out)
	return out, err
}

// DriveHeartbeat 续租。
func (c *Client) DriveHeartbeat(path string) error {
	return c.call(http.MethodPost, "/api/drive/heartbeat", proto.DrivePathReq{Path: path}, nil)
}

// DriveUnlock 释放锁。
func (c *Client) DriveUnlock(path string) error {
	return c.call(http.MethodPost, "/api/drive/unlock", proto.DrivePathReq{Path: path}, nil)
}

// DriveVersions 历史版本。
func (c *Client) DriveVersions(path string) ([]proto.VersionItem, error) {
	var out []proto.VersionItem
	err := c.call(http.MethodGet, "/api/drive/versions?path="+url.QueryEscape(path), nil, &out)
	if out == nil {
		out = []proto.VersionItem{}
	}
	return out, err
}

// DriveRestore 还原历史版本。
func (c *Client) DriveRestore(versionID string) error {
	return c.call(http.MethodPost, "/api/drive/versions/restore", proto.DriveRestoreReq{VersionID: versionID}, nil)
}

// DownloadDriveFile 下载网盘文件到 destDir（已存在则另存，不覆盖）。
func (c *Client) DownloadDriveFile(ctx context.Context, rel, destDir, id string, onProgress ProgressFunc) error {
	name := filepath.Base(rel)
	return c.download(ctx, "/api/drive/download?path="+url.QueryEscape(rel), name, destDir, id, onProgress)
}

// DownloadDriveOverwrite 下载并覆盖 dest 指定文件，给同步引擎用。
func (c *Client) DownloadDriveOverwrite(ctx context.Context, rel, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, _, err := c.OpenDriveDownload(ctx, rel)
	if err != nil {
		return err
	}
	defer rc.Close()
	part := dest + ".part"
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, rc)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return closeErr
	}
	_ = os.Remove(dest)
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return err
	}
	return nil
}

// OpenDriveDownload 打开网盘下载流。
func (c *Client) OpenDriveDownload(ctx context.Context, rel string) (io.ReadCloser, int64, error) {
	if rel == "" {
		return nil, 0, fmt.Errorf("缺少文件")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.BaseURL()+"/api/drive/download?path="+url.QueryEscape(rel), nil)
	if err != nil {
		return nil, 0, err
	}
	if c.cfg.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
	}
	resp, err := c.httpClient(0).Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("下载失败: %s", netHint(err))
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		defer resp.Body.Close()
		var env proto.Resp
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if env.Message != "" {
			return nil, 0, fmt.Errorf("%s", env.Message)
		}
		return nil, 0, fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}
	return resp.Body, resp.ContentLength, nil
}

// UploadDriveFile 上传到网盘相对路径（含文件名）。
func (c *Client) UploadDriveFile(ctx context.Context, localPath, rel, id string, onProgress ProgressFunc) error {
	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("打不开文件: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("%s 是文件夹", filepath.Base(localPath))
	}
	name := filepath.Base(rel)
	if name == "" || name == "." {
		name = filepath.Base(localPath)
		rel = name
	}
	total := fi.Size()
	report := func(done int64, state, msg string, speed int64) {
		if onProgress == nil {
			return
		}
		pct := 100.0
		if total > 0 {
			pct = float64(done) / float64(total) * 100
		}
		onProgress(Progress{ID: id, Name: name, Kind: "upload", Total: total,
			Done: done, Percent: pct, Speed: speed, State: state, Message: msg,
			DrivePath: driveDir(rel)})
	}
	report(0, "running", "正在比对…", 0)
	sum, err := hashFileCtx(ctx, localPath, func(n int64) {
		if total >= 256<<20 {
			report(0, "running", fmt.Sprintf("正在比对… %d%%", n*100/total), 0)
		}
	})
	if err != nil {
		if canceledErr(ctx, err) {
			report(0, "canceled", "已取消", 0)
			return ctx.Err()
		}
		report(0, "failed", "无法计算校验: "+err.Error(), 0)
		return err
	}

	var init proto.UploadInitResp
	if err := c.call(http.MethodPost, "/api/drive/upload/init", proto.DriveUploadInitReq{
		Path: rel, Size: total, SHA256: sum,
	}, &init); err != nil {
		report(0, "failed", err.Error(), 0)
		return err
	}
	if init.Skipped {
		report(total, "done", "已上传", 0)
		return nil
	}

	have := make(map[int]bool, len(init.Received))
	for _, i := range init.Received {
		have[i] = true
	}
	chunkSize := int64(init.ChunkSize)
	if chunkSize <= 0 {
		chunkSize = proto.ChunkSize
	}
	done := int64(len(have)) * chunkSize
	if done > total {
		done = total
	}
	buf := make([]byte, chunkSize)
	start := time.Now()
	sentBytes := int64(0)

	for i := 0; i < init.Chunks; i++ {
		select {
		case <-ctx.Done():
			report(done, "canceled", "已取消（下次可续传）", 0)
			return ctx.Err()
		default:
		}
		if have[i] {
			continue
		}
		off := int64(i) * chunkSize
		n, err := f.ReadAt(buf, off)
		if err != nil && err != io.EOF {
			report(done, "failed", "读文件失败: "+err.Error(), 0)
			return err
		}
		if err := c.putDriveChunk(ctx, init.UploadID, i, buf[:n]); err != nil {
			if canceledErr(ctx, err) {
				report(done, "canceled", "已取消（下次可续传）", 0)
				return err
			}
			report(done, "failed", err.Error(), 0)
			return err
		}
		done += int64(n)
		sentBytes += int64(n)
		var speed int64
		if el := time.Since(start).Seconds(); el > 0.5 {
			speed = int64(float64(sentBytes) / el)
		}
		report(done, "running", "", speed)
	}

	report(total, "running", doneHint(total), 0)
	var res proto.UploadDoneResp
	dctx, cancel := context.WithTimeout(ctx, doneTimeout(total))
	defer cancel()
	if err := c.callSlow(dctx, http.MethodPost, "/api/drive/upload/done",
		map[string]string{"uploadId": init.UploadID}, &res); err != nil {
		report(total, "failed", err.Error(), 0)
		return err
	}
	msg := ""
	if res.Archived {
		msg = "旧版本已存入版本库"
	}
	report(total, "done", msg, 0)
	return nil
}

func (c *Client) putDriveChunk(ctx context.Context, uploadID string, index int, data []byte) error {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			c.BaseURL()+fmt.Sprintf("/api/drive/upload/chunk?uploadId=%s&index=%d",
				url.QueryEscape(uploadID), index),
			bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.ContentLength = int64(len(data))
		resp, err := c.httpClient(5 * time.Minute).Do(req)
		if err != nil {
			lastErr = fmt.Errorf("第 %d 块上传失败: %s", index, netHint(err))
			if ctx.Err() != nil {
				return ctx.Err()
			}
			time.Sleep(time.Duration(attempt) * time.Second)
			continue
		}
		var env proto.Resp
		_ = json.NewDecoder(resp.Body).Decode(&env)
		resp.Body.Close()
		if env.Success {
			return nil
		}
		if env.Message != "" {
			return fmt.Errorf("第 %d 块被拒绝: %s", index, env.Message)
		}
		lastErr = fmt.Errorf("第 %d 块被拒绝（HTTP %d）", index, resp.StatusCode)
	}
	return lastErr
}

// driveDir 网盘文件所在目录。根目录记为 "."，避免空字符串在进度里被丢掉。
func driveDir(rel string) string {
	rel = filepath.ToSlash(rel)
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." || dir == "" {
		return "."
	}
	return dir
}
