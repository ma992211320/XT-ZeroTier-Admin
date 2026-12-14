// Package update 项目管理双端自动更新：向面板 GET /api/projects/latest 查最新版本，
// 只接受比当前更高的版本（防降级/防替换），下载后强制校验 sha256。
// 发布方式：把带版本号的 exe（安装版或绿色版）传到面板 downloads/ 即可。
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
)

// DefaultAPIBase 面板公网地址。
const DefaultAPIBase = "https://zero.kj1001.top"

// 产品渠道：储存端、用户端、远程打印各自独立发版。
const (
	ChannelStorage = "storage"
	ChannelClient  = "client"
	ChannelPrinter = "printer"
)

// BetaPrefix 测试版版本号前缀，如 CS1.0.12。测试版有自己的一条版本线，
// 装着测试版的机器只查测试版通道，正式版用户永远拿不到测试版。
const BetaPrefix = "CS"

// IsBeta 版本号是不是测试版（CS 开头，不分大小写）。
func IsBeta(version string) bool {
	return len(version) >= 2 && strings.EqualFold(version[:2], BetaPrefix)
}

// 形态：安装版走 Inno 静默升级，绿色版自替换。
const (
	EditionSetup    = "setup"
	EditionPortable = "portable"
)

// Info 一个可下载版本的描述。
type Info struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	PublishedAt string `json:"published_at"`
}

// editionSet 某一端的安装版 / 绿色版。
type editionSet struct {
	Setup    *Info `json:"setup"`
	Portable *Info `json:"portable"`
}

// apiResp 面板 GET /api/projects/latest 的返回体。
type apiResp struct {
	Success  bool        `json:"success"`
	Storage  *editionSet `json:"storage"`
	Client   *editionSet `json:"client"`
	Printer  *editionSet `json:"printer"`
	ZeroTier *Info       `json:"zerotier"`
	// ZeroTier7 Win7/8 能用的旧版 ZeroTier（新版只支持 Win10 及以上）。
	ZeroTier7 *Info  `json:"zerotier7"`
	Message   string `json:"message"`
}

// Check 查询更新。product 取 ChannelStorage / ChannelClient，
// edition 取 EditionSetup / EditionPortable。
// 返回 nil 表示已是最新（或清单里没有该形态的包）。current 版本非法视为 0.0.0。
func Check(apiBase, product, edition, current string, timeout time.Duration) (*Info, error) {
	if apiBase == "" {
		apiBase = DefaultAPIBase
	}
	// auth=1：本客户端下载受限安装包（储存端）时会带本机授权，清单里给 /api/pkg/ 地址
	endpoint := strings.TrimRight(apiBase, "/") + "/api/projects/latest?auth=1"
	if IsBeta(current) {
		endpoint += "&channel=beta"
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(endpoint)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var body apiResp
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("HTTP %d，返回不是JSON", resp.StatusCode)
	}
	if !body.Success {
		msg := body.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s", msg)
	}

	pack := body.Client
	switch product {
	case ChannelStorage:
		pack = body.Storage
	case ChannelPrinter:
		pack = body.Printer
	}
	if pack == nil {
		return nil, nil
	}
	info := pack.Portable
	if edition == EditionSetup {
		info = pack.Setup
	}
	if info == nil || info.URL == "" || info.SHA256 == "" {
		return nil, nil
	}
	if IsBeta(info.Version) != IsBeta(current) {
		return nil, nil // 测试版和正式版两条线互不升级
	}
	if CompareVersions(info.Version, current) <= 0 {
		return nil, nil
	}
	rememberCheck(product, edition, current, info)
	return info, nil
}

// checkMemo 记住本进程最近一次查到的可更新版本。
// 「立即更新」紧跟在弹窗之后，不应再打一次清单接口。
type checkMemo struct {
	mu      sync.Mutex
	product string
	edition string
	current string
	info    Info
	at      time.Time
	ok      bool
}

var memo checkMemo

func rememberCheck(product, edition, current string, info *Info) {
	if info == nil {
		return
	}
	memo.mu.Lock()
	memo.product = product
	memo.edition = edition
	memo.current = current
	memo.info = *info
	memo.at = time.Now()
	memo.ok = true
	memo.mu.Unlock()
}

// Fresh 返回本进程刚查到、且仍高于 current 的版本。过期或渠道不符则返回 nil。
func Fresh(product, edition, current string, maxAge time.Duration) *Info {
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if !memo.ok || time.Since(memo.at) > maxAge {
		return nil
	}
	if memo.product != product || memo.edition != edition || memo.current != current {
		return nil
	}
	if CompareVersions(memo.info.Version, current) <= 0 {
		return nil
	}
	cp := memo.info
	return &cp
}

// Resolve 优先用短时缓存。缓存没有或已过期时才请求清单。
func Resolve(apiBase, product, edition, current string, timeout, maxAge time.Duration) (*Info, error) {
	if info := Fresh(product, edition, current, maxAge); info != nil {
		return info, nil
	}
	return Check(apiBase, product, edition, current, timeout)
}

// CheckZeroTier 取面板托管的 ZeroTier MSI。未发布时返回 (nil, nil)。
func CheckZeroTier(apiBase string, timeout time.Duration) (*Info, error) {
	return CheckZeroTierFor(apiBase, false, timeout)
}

// CheckZeroTierFor win7=true 时取 Win7/8 能用的旧版 ZeroTier。
func CheckZeroTierFor(apiBase string, win7 bool, timeout time.Duration) (*Info, error) {
	if apiBase == "" {
		apiBase = DefaultAPIBase
	}
	endpoint := strings.TrimRight(apiBase, "/") + "/api/projects/latest"
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(endpoint)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body apiResp
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("HTTP %d，返回不是JSON", resp.StatusCode)
	}
	if !body.Success {
		msg := body.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s", msg)
	}
	info := body.ZeroTier
	if win7 {
		info = body.ZeroTier7
	}
	if info == nil || info.URL == "" || info.SHA256 == "" {
		return nil, nil
	}
	return info, nil
}

// Download 把 info.URL 下载到 destDir 下的临时名，校验 sha256 后改成正式名并返回路径。
// progress 可为 nil；done/total 单位字节，total 未知时为 info.Size。
func Download(info *Info, destDir string, timeout time.Duration, progress func(done, total int64)) (string, error) {
	return DownloadWith(info, nil, destDir, timeout, progress)
}

// DownloadWith 同 Download，额外带请求头（储存端下载自己的安装包要带本机授权 X-Storaged-Install / X-Storaged-Refresh）。
func DownloadWith(info *Info, header map[string]string, destDir string, timeout time.Duration, progress func(done, total int64)) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, info.URL, nil)
	if err != nil {
		return "", err
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", fmt.Errorf("没有下载权限（HTTP %d）：本机授权无效或已过期", resp.StatusCode)
	default:
		return "", fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = info.Size
	}

	name := filepath.Base(strings.TrimRight(info.URL, "/"))
	if decoded, err := url.PathUnescape(name); err == nil && decoded != "" {
		name = filepath.Base(decoded)
	}
	tmp := filepath.Join(destDir, name+".part")
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}

	h := sha256.New()
	var done int64
	buf := make([]byte, 256*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(tmp)
				return "", werr
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(tmp)
			return "", rerr
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}

	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, info.SHA256) {
		os.Remove(tmp)
		return "", fmt.Errorf("校验失败：文件 sha256 与清单不符，已丢弃（可能下载损坏或被篡改）")
	}

	final := filepath.Join(destDir, name)
	os.Remove(final)
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return final, nil
}

// CompareVersions 比较 "x.y.z" 数字版本：a>b 返回 1，相等 0，a<b 返回 -1。
// 段数不齐按 0 补；非数字段按 0 处理。测试版的 CS 前缀先去掉再比（CS1.0.11 > CS1.0.2）。
func CompareVersions(a, b string) int {
	if IsBeta(a) {
		a = a[2:]
	}
	if IsBeta(b) {
		b = b[2:]
	}
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(strings.TrimSpace(pa[i]))
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(strings.TrimSpace(pb[i]))
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}
