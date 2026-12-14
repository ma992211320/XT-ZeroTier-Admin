// Package pmcloud 项目管理云端（测试版）：储存端连不上时的离线暂存和云端保留镜像。
//
// 文件数据不经过网站：上传按网站签好的地址分块直传 COS；下载走网站鉴权后由 nginx
// 从 COS 内网转发。网站只管权限、容量和每个云端文件的状态。
package pmcloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"pinming-projects/internal/cloudio"
	"strconv"
	"strings"
	"time"
)

// Error 网站返回的业务错误。
type Error struct {
	Code    string
	Message string
	HTTP    int
}

func (e *Error) Error() string { return e.Message }

// IsCode 错误是否为网站返回的某个业务码。
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// API 调网站的项目云端接口。Token 非空时带 Bearer（用户端账号令牌）。
type API struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func (a *API) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Call POST JSON，解出信封里的 data。
func (a *API) Call(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(a.Base, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.Token)
	}
	resp, err := a.client().Do(req)
	if err != nil {
		return fmt.Errorf("连不上网站：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var env struct {
		OK      bool            `json:"ok"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode == http.StatusNotFound {
			return &Error{Code: "NOT_SUPPORTED", Message: "网站还不支持项目云端", HTTP: 404}
		}
		return fmt.Errorf("网站返回异常（HTTP %d）", resp.StatusCode)
	}
	if !env.OK {
		msg := env.Message
		if msg == "" {
			msg = "网站拒绝了请求"
		}
		return &Error{Code: env.Code, Message: msg, HTTP: resp.StatusCode}
	}
	if out == nil || len(env.Data) == 0 {
		return nil
	}
	return json.Unmarshal(env.Data, out)
}

// Part 一个待传分块及其预签名地址。
type Part struct {
	N   int    `json:"n"`
	URL string `json:"url"`
}

// UploadPlan upload/init、mirror/init 的返回。
type UploadPlan struct {
	FileID    int64  `json:"file_id"`
	State     string `json:"state"`
	Done      bool   `json:"done"`
	PartSize  int64  `json:"part_size"`
	PartCount int    `json:"part_count"`
	Parts     []Part `json:"parts"`
}

// ErrURLExpired 分块地址过期（12 小时），调用方重新 init 换一批再传。
var ErrURLExpired = errors.New("上传地址已过期")

// PutParts 把 plan 里还没传的块从本地文件直传 COS。onBytes 报告累计已传字节（含之前传过的）。
func PutParts(ctx context.Context, path string, size int64, plan UploadPlan, onBytes func(int64)) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打不开文件: %w", err)
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil {
		return err
	} else if st.Size() != size {
		return fmt.Errorf("文件在上传期间被修改了，请重新上传")
	}
	partLen := func(n int) int64 {
		if n < plan.PartCount {
			return plan.PartSize
		}
		return size - plan.PartSize*int64(plan.PartCount-1)
	}
	done := size
	for _, p := range plan.Parts {
		done -= partLen(p.N)
	}
	if onBytes != nil {
		onBytes(done)
	}
	buf := make([]byte, plan.PartSize)
	for _, p := range plan.Parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := partLen(p.N)
		if _, err := io.ReadFull(cloudio.Reader(ctx, io.NewSectionReader(f, int64(p.N-1)*plan.PartSize, n)), buf[:n]); err != nil && !(errors.Is(err, io.EOF) && n == 0) {
			return fmt.Errorf("读文件失败: %w", err)
		}
		if err := putPart(ctx, p.URL, buf[:n]); err != nil {
			return err
		}
		done += n
		if onBytes != nil {
			onBytes(done)
		}
	}
	return nil
}

// putPart 传一块，网络抖动重试 3 次。签名过期直接返回 ErrURLExpired。
func putPart(ctx context.Context, url string, data []byte) error {
	// 按 64KB/s 的最低速度给时间，免得慢网络被掐断
	hc := &http.Client{Timeout: 60*time.Second + time.Duration(len(data)/(64<<10))*time.Second}
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 2 * time.Second):
			}
		}
		bodyReader := cloudio.Reader(ctx, bytes.NewReader(data))
		if len(data) == 0 {
			bodyReader = http.NoBody
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bodyReader)
		if err != nil {
			return err
		}
		req.ContentLength = int64(len(data))
		resp, err := hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			last = fmt.Errorf("上传到云端失败：%w", err)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil
		}
		if resp.StatusCode == http.StatusForbidden && bytes.Contains(body, []byte("Expired")) {
			return ErrURLExpired
		}
		last = fmt.Errorf("云端拒收分块（HTTP %d）", resp.StatusCode)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			if resp.StatusCode == http.StatusForbidden {
				return ErrURLExpired // 签名不对或过期都换一批地址重来
			}
			return last
		}
	}
	return last
}

// Download 断点下载到 dest：先写 dest+".part"，按 size 续传，完整后核对 SHA-256 再改名。
// newReq 按偏移量造请求（带鉴权头）。
func Download(ctx context.Context, hc *http.Client, newReq func(ctx context.Context) (*http.Request, error), dest string, size int64, sum string, onBytes func(int64)) error {
	tmp := dest + ".part"
	var have int64
	if st, err := os.Stat(tmp); err == nil {
		have = st.Size()
		if have > size {
			_ = os.Remove(tmp)
			have = 0
		}
	}
	if have < size || size == 0 {
		req, err := newReq(ctx)
		if err != nil {
			return err
		}
		if have > 0 {
			req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
		}
		resp, err := hc.Do(req)
		if err != nil {
			return fmt.Errorf("从云端下载失败：%w", err)
		}
		defer resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusPartialContent && have > 0:
		case resp.StatusCode == http.StatusOK:
			have = 0
		default:
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			var env struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if json.Unmarshal(b, &env) == nil && env.Message != "" {
				return &Error{Code: env.Code, Message: env.Message, HTTP: resp.StatusCode}
			}
			return fmt.Errorf("从云端下载失败（HTTP %d）", resp.StatusCode)
		}
		flag := os.O_CREATE | os.O_WRONLY
		if have > 0 {
			flag |= os.O_APPEND
		} else {
			flag |= os.O_TRUNC
		}
		f, err := os.OpenFile(tmp, flag, 0o600)
		if err != nil {
			return err
		}
		w := io.Writer(f)
		if onBytes != nil {
			w = &countWriter{w: f, n: have, fn: onBytes}
			onBytes(have)
		}
		_, cerr := io.Copy(w, io.LimitReader(resp.Body, size-have))
		ferr := f.Close()
		if cerr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("下载中断（已保留断点）：%w", cerr)
		}
		if ferr != nil {
			return ferr
		}
	}
	st, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	if st.Size() != size {
		return fmt.Errorf("下载不完整（%d/%d 字节），下次继续", st.Size(), size)
	}
	got, err := FileSHA256(tmp)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, sum) {
		_ = os.Remove(tmp)
		return fmt.Errorf("云端文件校验不符，已丢弃，下次重新下载")
	}
	_ = os.Remove(dest)
	return os.Rename(tmp, dest)
}

type countWriter struct {
	w  io.Writer
	n  int64
	fn func(int64)
	at time.Time
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	if time.Since(c.at) > 300*time.Millisecond {
		c.at = time.Now()
		c.fn(c.n)
	}
	return n, err
}

// FileSHA256 文件内容的 SHA-256（小写十六进制）。
func FileSHA256(path string) (string, error) {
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

// NewOpID 一次上传的操作 ID，重试时复用同一个，网站据此不重复建记录。
func NewOpID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
