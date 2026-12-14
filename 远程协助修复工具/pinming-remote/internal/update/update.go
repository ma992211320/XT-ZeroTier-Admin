// Package update 协助端自动更新：向面板 GET /api/assist/latest 查最新版本，
// 只接受比当前更高的版本（防降级/防替换），下载后强制校验 sha256。
// 发布方式：把带版本号的 exe 传到面板 downloads/ 目录即可，无需改任何配置。
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Info 一个可下载版本的描述（对应清单里 setup / portable 二选一）。
type Info struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	PublishedAt string `json:"published_at"`
}

// apiResp 面板 GET /api/assist/latest 的返回体。
type apiResp struct {
	Success        bool   `json:"success"`
	Channel        string `json:"channel"`
	Version        string `json:"version"`
	Setup          *Info  `json:"setup"`
	Portable       *Info  `json:"portable"`
	ZeroTier       *Info  `json:"zerotier"`
	Box            *Info  `json:"box"`
	LockConfigTool *Info  `json:"lockConfigTool"`
	Message        string `json:"message"`
}

// fetchManifest 拉一次清单。
func fetchManifest(apiBase string, timeout time.Duration) (*apiResp, error) {
	return fetchManifestChannel(apiBase, timeout, false)
}

func fetchManifestChannel(apiBase string, timeout time.Duration, beta bool) (*apiResp, error) {
	query := ""
	if beta {
		query = "?channel=beta"
	}
	return fetchManifestQuery(apiBase, timeout, query)
}

func fetchManifestQuery(apiBase string, timeout time.Duration, query string) (*apiResp, error) {
	url := strings.TrimRight(apiBase, "/") + "/api/assist/latest" + query
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// 面板 nginx 的 error_page 404 会丢掉查询参数、转回默认清单（XT远程修复助手），
	// 非 200 一律不信，免得独立程序「更新」成别的软件。
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d，暂无可用版本", resp.StatusCode)
	}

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
	return &body, nil
}

// CheckZeroTier 取面板托管的 ZeroTier 安装包（协助端一键安装用）。
// 面板没放安装包时返回 (nil, nil)。
func CheckZeroTier(apiBase string, timeout time.Duration) (*Info, error) {
	return checkThirdParty(apiBase, timeout, func(r *apiResp) *Info { return r.ZeroTier })
}

// CheckBox 取面板托管的品茗盒子安装包（协助端一键安装用）。
// 盒子里的 Tools\RockTool\ReadLock.exe 是拿授权总数/到期日的唯一来源。
// 面板没放安装包时返回 (nil, nil)。
func CheckBox(apiBase string, timeout time.Duration) (*Info, error) {
	return checkThirdParty(apiBase, timeout, func(r *apiResp) *Info { return r.Box })
}

// CheckLockConfigTool 取面板托管的「新加密锁客户端配置程序.exe」（按需复制到业务目录）。
// 面板没放该文件时返回 (nil, nil)。
func CheckLockConfigTool(apiBase string, timeout time.Duration) (*Info, error) {
	return checkThirdParty(apiBase, timeout, func(r *apiResp) *Info { return r.LockConfigTool })
}

// checkThirdParty 清单里第三方安装包的取值：缺项或缺 url/sha256 都按「未发布」处理，
// 由上层提示联系管理员，不去猜下载地址。
func checkThirdParty(apiBase string, timeout time.Duration, pick func(*apiResp) *Info) (*Info, error) {
	body, err := fetchManifest(apiBase, timeout)
	if err != nil {
		return nil, err
	}
	info := pick(body)
	if info == nil || info.URL == "" || info.SHA256 == "" {
		return nil, nil
	}
	return info, nil
}

// Check 查询更新。channel 取 "setup" 或 "portable"；返回 nil 表示已是最新
// （或清单里没有该形态的包）。current 版本非法视为 0.0.0。
func Check(apiBase, channel, current string, timeout time.Duration) (*Info, error) {
	body, err := fetchManifestChannel(apiBase, timeout, strings.HasPrefix(current, "CS"))
	if err != nil {
		return nil, err
	}

	info := body.Portable
	if channel == "setup" {
		info = body.Setup
	}
	if info == nil || info.URL == "" || info.SHA256 == "" {
		return nil, nil
	}
	if CompareVersions(info.Version, current) <= 0 {
		return nil, nil
	}
	return info, nil
}

// CheckXTBox requires an explicit release channel, even for beta builds with numeric versions.
func CheckXTBox(apiBase, channel, current string, timeout time.Duration) (*Info, error) {
	if channel != "stable" && channel != "beta" {
		return nil, fmt.Errorf("无效的 XT盒子更新通道：%s", channel)
	}
	body, err := fetchManifestQuery(apiBase, timeout, "?app=xtbox&channel="+channel)
	if err != nil {
		return nil, err
	}
	if body.Channel != channel {
		return nil, fmt.Errorf("更新清单的通道与当前版本不一致")
	}
	info := body.Setup
	if info == nil || info.URL == "" || info.SHA256 == "" || CompareVersions(info.Version, current) <= 0 {
		return nil, nil
	}
	return info, nil
}

// CheckApp 同一清单接口上的其他独立程序（如 XT网络锁助手，app=lockhelper），
// 只看它自己的安装包；返回 nil 表示已是最新。
func CheckApp(apiBase, app, current string, timeout time.Duration) (*Info, error) {
	query := "?app=" + app
	if strings.HasPrefix(current, "CS") {
		query += "&channel=beta"
	}
	body, err := fetchManifestQuery(apiBase, timeout, query)
	if err != nil {
		return nil, err
	}
	info := body.Setup
	if info == nil || info.URL == "" || info.SHA256 == "" || CompareVersions(info.Version, current) <= 0 {
		return nil, nil
	}
	return info, nil
}

// CheckAppAuth 同 CheckApp，但告诉面板本客户端下载时会带登录令牌（auth=1）：
// 受下载门槛管的软件（网络锁助手、组网助手）清单里给 /api/pkg/ 地址，要配合 DownloadAuth 下载。
func CheckAppAuth(apiBase, app, current string, timeout time.Duration) (*Info, error) {
	query := "?app=" + app + "&auth=1"
	if strings.HasPrefix(current, "CS") {
		query += "&channel=beta"
	}
	body, err := fetchManifestQuery(apiBase, timeout, query)
	if err != nil {
		return nil, err
	}
	info := body.Setup
	if info == nil || info.URL == "" || info.SHA256 == "" || CompareVersions(info.Version, current) <= 0 {
		return nil, nil
	}
	return info, nil
}

// Download 把 info.URL 下载到 destDir 下的临时名，校验 sha256 后改成正式名并返回路径。
// progress 可为 nil；done/total 单位字节，total 未知时为 info.Size。
func Download(info *Info, destDir string, timeout time.Duration, progress func(done, total int64)) (string, error) {
	return DownloadAuth(info, "", destDir, timeout, progress)
}

// DownloadAuth 同 Download，token 非空时带 Authorization: Bearer（/api/pkg/ 受限安装包要登录且有权限）。
func DownloadAuth(info *Info, token, destDir string, timeout time.Duration, progress func(done, total int64)) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, info.URL, nil)
	if err != nil {
		return "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return "", fmt.Errorf("请先登录本站账号再更新")
	case http.StatusForbidden:
		return "", fmt.Errorf("没有下载权限：需要会员或单独购买")
	default:
		return "", fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = info.Size
	}

	name := filepath.Base(strings.TrimRight(info.URL, "/"))
	if decoded, err := urlPathUnescape(name); err == nil && decoded != "" {
		name = decoded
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
// 段数不齐按 0 补；非数字段按 0 处理。
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(strings.TrimPrefix(a, "CS"), "."), strings.Split(strings.TrimPrefix(b, "CS"), ".")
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

// urlPathUnescape 解 URL 编码的文件名（下载地址里中文名是 %E5%93%81... 形式）。
func urlPathUnescape(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			v, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
			if err != nil {
				return "", err
			}
			b.WriteByte(byte(v))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), nil
}
