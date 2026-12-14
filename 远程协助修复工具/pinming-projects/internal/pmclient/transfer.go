package pmclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"pinming-projects/internal/proto"
)

// 传输层：上传按块走，断了从没传完的块接着传；下载用 Range 续传到 .part
// 临时文件，收全了再改名，这样中途断线不会在目标目录留下半个文件。

// Progress 一次传输的进度。
type Progress struct {
	ID        string  `json:"id"`
	Server    string  `json:"server,omitempty"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"` // upload / download
	Total     int64   `json:"total"`
	Done      int64   `json:"done"`
	Percent   float64 `json:"percent"`
	Speed     int64   `json:"speed"` // 字节/秒
	State     string  `json:"state"` // waiting/running/done/failed/canceled
	Message   string  `json:"message"`
	LocalPath string  `json:"localPath,omitempty"`
	ShareID   string  `json:"shareId,omitempty"`
	ProjectID string  `json:"projectId,omitempty"`
	Category  string  `json:"category,omitempty"`
	RelDir    string  `json:"relDir,omitempty"`
	ScanPath  string  `json:"scanPath,omitempty"`
	DrivePath string  `json:"drivePath,omitempty"` // 网盘目录；根目录记为 "."
	Cloud     bool    `json:"cloud,omitempty"`     // 这个上传走云端（界面据此不再提示「改传云端」）
}

// ProgressFunc 进度回调，界面据此刷新传输队列。
type ProgressFunc func(Progress)

// UploadTarget 上传落点。
type UploadTarget struct {
	ShareID   string
	ProjectID string
	Category  string
	ScanPath  string
	RelDir    string
	Overwrite bool
	Name      string // 落地文件名；空则用本机文件名（扫描共享同名改名时用）
}

// UploadFile 上传单个文件，支持断点续传。
//
// 流程：init 拿到会话和已收块 → 只补没传的块 → done 触发储存端的
// 准入检查与落库。中途取消不会破坏已传的块，下次接着传。
func (c *Client) UploadFile(ctx context.Context, path string, tgt UploadTarget, id string, onProgress ProgressFunc) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打不开文件: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("%s 是文件夹，请展开后再传", filepath.Base(path))
	}

	name := filepath.Base(path)
	if tgt.Name != "" {
		name = tgt.Name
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
			Done: done, Percent: pct, Speed: speed, State: state, Message: msg})
	}
	report(0, "running", "正在比对…", 0)
	if err := c.ensureTargetDir(ctx, tgt); err != nil {
		if ctx.Err() != nil {
			report(0, "canceled", "已取消", 0)
			return ctx.Err()
		}
		report(0, "failed", err.Error(), 0)
		return err
	}
	sum, err := hashFileCtx(ctx, path, func(n int64) {
		if total >= 256<<20 { // 大文件比对要一会儿，给个进度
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
	initReq := proto.UploadInitReq{
		ShareID: tgt.ShareID, ProjectID: tgt.ProjectID,
		Category: tgt.Category, Name: name, Size: total, RelDir: tgt.RelDir,
		SHA256: sum,
	}
	if tgt.ProjectID == "" && tgt.ShareID != "" {
		initReq.Kind = "scan"
		initReq.ScanPath = tgt.ScanPath
		initReq.RelDir = ""
	}
	err = c.doCall(ctx, http.MethodPost, "/api/upload/init", initReq, &init)
	if err != nil {
		if canceledErr(ctx, err) {
			report(0, "canceled", "已取消", 0)
			return ctx.Err()
		}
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
	done := int64(len(have)) * chunkSize
	if done > total {
		done = total
	}
	if len(have) > 0 {
		report(done, "running", fmt.Sprintf("续传：已有 %d/%d 块", len(have), init.Chunks), 0)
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
		if n == 0 && total > 0 {
			break
		}

		if err := c.putChunk(ctx, init.UploadID, i, buf[:n]); err != nil {
			if canceledErr(ctx, err) {
				report(done, "canceled", "已取消（下次可续传）", 0)
				if ctx.Err() != nil {
					return ctx.Err()
				}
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
	err = c.callSlow(dctx, http.MethodPost, "/api/upload/done", map[string]any{
		"uploadId": init.UploadID, "overwrite": tgt.Overwrite,
	}, &res)
	cancel()
	if err != nil {
		report(total, "failed", err.Error(), 0)
		return err
	}
	msg := ""
	if res.Name != name {
		msg = "已另存为 " + res.Name
	} else if res.Archived {
		msg = "旧版本已存入版本库"
	}
	report(total, "done", msg, 0)
	return nil
}

// doneHint 传完后等储存端入库时的提示，大文件说明要等一会儿。
func doneHint(size int64) string {
	if size >= 1<<30 {
		return "正在校验并入库…大文件需要几分钟，请勿关闭"
	}
	return "正在校验并入库…"
}

// hashFileCtx 同 hashFile，每读 4 MiB 看一次是否已取消，并回报已读字节数。
// 几个 GB 的文件要算几十秒，不能让「取消」等它算完。
func hashFileCtx(ctx context.Context, path string, onRead func(int64)) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 4<<20)
	var n int64
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		k, err := f.Read(buf)
		if k > 0 {
			h.Write(buf[:k])
			n += int64(k)
			if onRead != nil && time.Since(last) > 500*time.Millisecond {
				onRead(n)
				last = time.Now()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// canceledErr 判断这次失败是不是用户点了取消。块上传走 context 时，
// 错误文案经常是 "context canceled"，不能当成普通传输失败。
func canceledErr(ctx context.Context, err error) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	return errors.Is(err, context.Canceled)
}

// putChunk 上传一个块。块级别重试 3 次，网络抖一下不至于整个文件重来。
func (c *Client) putChunk(ctx context.Context, uploadID string, index int, data []byte) error {
	path := fmt.Sprintf("/api/upload/chunk?uploadId=%s&index=%d",
		url.QueryEscape(uploadID), index)

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			c.BaseURL()+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
		req.Header.Set(proto.FeatureHeader, proto.FeatureScan)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.ContentLength = int64(len(data))

		// 单块 4 MiB，慢速网络也该在 5 分钟内传完
		resp, err := c.httpClient(5 * time.Minute).Do(req)
		if err != nil {
			lastErr = fmt.Errorf("第 %d 块上传失败: %s", index, netHint(err))
			if ctx.Err() != nil {
				return ctx.Err()
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
			continue
		}
		var env proto.Resp
		_ = json.NewDecoder(resp.Body).Decode(&env)
		resp.Body.Close()
		if env.Success {
			return nil
		}
		// 服务端明确拒绝（权限、会话过期）时重试没有意义
		return fmt.Errorf("第 %d 块被拒绝: %s", index, env.Message)
	}
	return lastErr
}

// ---------------------------------------------------------------------------
// 下载
// ---------------------------------------------------------------------------

// DownloadFile 下载单个文件到 destDir，支持断点续传。
func (c *Client) DownloadFile(ctx context.Context, fileID, name, destDir, id string, onProgress ProgressFunc) error {
	return c.download(ctx, "/api/download?f="+url.QueryEscape(fileID), name, destDir, id, onProgress)
}

// DownloadVersion 下载某个历史版本到 destDir。
func (c *Client) DownloadVersion(ctx context.Context, versionID, name, destDir, id string, onProgress ProgressFunc) error {
	return c.download(ctx, "/api/versions/download?v="+url.QueryEscape(versionID), name, destDir, id, onProgress)
}

// zipQueryLimit 超过这个长度就改走 POST，避免勾选很多时查询串被截断。
const zipQueryLimit = 1500

// DownloadProjectZip 打包下载项目。relPath 为分类内子路径，"." 表示分类根；fileIDs 非空时只打包这些项。
func (c *Client) DownloadProjectZip(ctx context.Context, projectID, category, relPath string, fileIDs []string, name, destDir, id string, onProgress ProgressFunc) error {
	q := url.Values{}
	q.Set("projectId", projectID)
	if category != "" {
		q.Set("category", category)
	}
	if relPath != "" {
		q.Set("path", relPath)
	}
	for _, f := range fileIDs {
		f = strings.TrimSpace(f)
		if f != "" {
			q.Add("f", f)
		}
	}
	method, p, body := zipHTTP("/api/download/zip", q)
	return c.downloadBody(ctx, method, p, body, name, destDir, id, onProgress)
}

// DownloadScanZip 打包下载扫描共享。fileIDs 非空时只打包这些项，否则打包 rel 目录。
func (c *Client) DownloadScanZip(ctx context.Context, shareID, rel string, fileIDs []string, name, destDir, id string, onProgress ProgressFunc) error {
	q := url.Values{}
	q.Set("shareId", shareID)
	q.Set("path", rel)
	for _, f := range fileIDs {
		f = strings.TrimSpace(f)
		if f != "" {
			q.Add("f", f)
		}
	}
	method, p, body := zipHTTP("/api/scan/zip", q)
	return c.downloadBody(ctx, method, p, body, name, destDir, id, onProgress)
}

func zipHTTP(base string, q url.Values) (method, path string, body io.Reader) {
	enc := q.Encode()
	if len(enc) > zipQueryLimit {
		return http.MethodPost, base, strings.NewReader(enc)
	}
	if enc == "" {
		return http.MethodGet, base, nil
	}
	return http.MethodGet, base + "?" + enc, nil
}

func (c *Client) download(ctx context.Context, path, name, destDir, id string, onProgress ProgressFunc) error {
	return c.downloadBody(ctx, http.MethodGet, path, nil, name, destDir, id, onProgress)
}

func (c *Client) downloadBody(ctx context.Context, method, path string, body io.Reader, name, destDir, id string, onProgress ProgressFunc) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	source := method + ":" + path
	if method != http.MethodGet {
		source += ":" + id
	}
	part := DownloadStagePath(destDir, c.ServerKey(), source)
	release, err := lockDownloadStage(ctx, part)
	if err != nil {
		return err
	}
	defer release()

	// 已有 .part 就从断点接着要。打包走 POST 时不能续传，每次从头下。
	var offset int64
	if method == http.MethodGet {
		if fi, err := os.Stat(part); err == nil {
			offset = fi.Size()
		}
	}

	if onProgress != nil {
		onProgress(Progress{ID: id, Name: name, Kind: "download", Done: offset, State: "running"})
	}

	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL()+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Secret)
	req.Header.Set(proto.FeatureHeader, proto.FeatureScan)
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	client := c.httpClient(0) // 大文件下载不设总超时
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %s", netHint(err))
	}
	if offset > 0 && (resp.StatusCode == http.StatusRequestedRangeNotSatisfiable ||
		(resp.StatusCode == http.StatusPartialContent && !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", offset)))) {
		// 断点越界或服务端没有从请求的位置返回数据，重新下载时从头写入。
		_ = resp.Body.Close()
		retry := req.Clone(ctx)
		retry.Header.Del("Range")
		resp, err = client.Do(retry)
		if err != nil {
			return fmt.Errorf("下载失败: %s", netHint(err))
		}
		offset = 0
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0 // 服务端不认 Range，从头来
	case http.StatusPartialContent:
		if offset == 0 {
			return fmt.Errorf("下载失败：储存端没有返回完整文件")
		}
	default:
		var env proto.Resp
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if env.Message != "" {
			return fmt.Errorf("%s", env.Message)
		}
		return fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}

	total := responseTotal(resp, offset)
	flag := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flag |= os.O_APPEND
	} else {
		flag |= os.O_TRUNC
	}
	out, err := os.OpenFile(part, flag, 0o644)
	if err != nil {
		return err
	}

	done := offset
	start := time.Now()
	buf := make([]byte, 256<<10)
	for {
		select {
		case <-ctx.Done():
			out.Close()
			if onProgress != nil {
				onProgress(Progress{ID: id, Name: name, Kind: "download", Total: total,
					Done: done, State: "canceled", Message: "已取消（下次可续传）"})
			}
			return ctx.Err()
		default:
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			done += int64(n)
			if onProgress != nil {
				pct := 0.0
				if total > 0 {
					pct = float64(done) / float64(total) * 100
				}
				var speed int64
				if el := time.Since(start).Seconds(); el > 0.5 {
					speed = int64(float64(done-offset) / el)
				}
				onProgress(Progress{ID: id, Name: name, Kind: "download", Total: total,
					Done: done, Percent: pct, Speed: speed, State: "running"})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return fmt.Errorf("下载中断（已保留断点，可重试）: %v", rerr)
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	final, err := CommitDownload(part, destDir, name)
	if err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(Progress{ID: id, Name: filepath.Base(final), Kind: "download",
			Total: total, Done: done, Percent: 100, State: "done",
			Message: "已存到 " + destDir, LocalPath: final})
	}
	return nil
}

// responseTotal 取进度分母。没有 Content-Length 时用未压缩大小；都没有则为 0，禁止把 -1 交给界面。
func responseTotal(resp *http.Response, offset int64) int64 {
	if resp != nil && resp.ContentLength >= 0 {
		n := resp.ContentLength + offset
		if n < 0 {
			return 0
		}
		return n
	}
	if resp == nil {
		return 0
	}
	raw := strings.TrimSpace(resp.Header.Get(proto.HeaderUncompressedSize))
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// DownloadStagePath 按储存端和远端文件标识隔离下载断点。
func DownloadStagePath(destDir, server, source string) string {
	sum := sha256.Sum256([]byte(server + "\x00" + source))
	return filepath.Join(destDir, ".xt-download-"+hex.EncodeToString(sum[:16])+".part")
}

type downloadStageLock struct {
	slot chan struct{}
	refs int
}

var downloadStageLocks = struct {
	sync.Mutex
	stages map[string]*downloadStageLock
}{stages: map[string]*downloadStageLock{}}

// lockDownloadStage 允许同一远端文件重试续传，同时防止两个下载写同一个断点。
func lockDownloadStage(ctx context.Context, part string) (func(), error) {
	downloadStageLocks.Lock()
	lock := downloadStageLocks.stages[part]
	if lock == nil {
		lock = &downloadStageLock{slot: make(chan struct{}, 1)}
		downloadStageLocks.stages[part] = lock
	}
	lock.refs++
	downloadStageLocks.Unlock()

	releaseRef := func() {
		downloadStageLocks.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(downloadStageLocks.stages, part)
		}
		downloadStageLocks.Unlock()
	}
	select {
	case lock.slot <- struct{}{}:
		return func() {
			<-lock.slot
			releaseRef()
		}, nil
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	}
}

// CommitDownload 为已完成的断点文件原子占用一个空闲目标名，避免并发覆盖。
func CommitDownload(stage, destDir, name string) (string, error) {
	name = filepath.Base(name)
	if name == "." || name == ".." || name == string(filepath.Separator) {
		return "", fmt.Errorf("无效的下载文件名")
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		dest := filepath.Join(destDir, name)
		if i > 1 {
			dest = filepath.Join(destDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		placeholder, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := placeholder.Close(); err != nil {
			_ = os.Remove(dest)
			return "", err
		}
		if err := os.Rename(stage, dest); err != nil {
			_ = os.Remove(dest)
			return "", err
		}
		return dest, nil
	}
	return "", fmt.Errorf("无法为下载文件分配空闲文件名")
}
