// Package unlock 解锁测试：经出口访问各流媒体 / AI 服务，判断能不能用、识别成哪个地区。
//
// 判断方法与 Clash Verge Rev 的解锁测试一致（同样的公开接口和判定条件），代码为本项目自行实现。
// 网络请求走调用方传入的 http.Client（XT组网助手里是绑定出口 ZeroTier 网卡的客户端），
// 本包只管请求和解析，可在 Linux 上用 httptest 测试。
package unlock

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 状态
const (
	Yes      = "yes"      // 支持
	No       = "no"       // 不支持
	Failed   = "failed"   // 测试失败（连不上、页面变了）
	Original = "original" // Netflix 仅自制剧
)

// Item 一项测试结果。Region 是两位或三位国家 / 地区代码。
type Item struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Region  string `json:"region"`
	Detail  string `json:"detail"`
	Checked string `json:"checked"`
	// LatencyMS 是本项检测的总耗时（含解析、连接和多次接口请求），-1 表示未执行。
	LatencyMS int64 `json:"latency_ms"`
}

// Names 测试项，按界面顺序。
var Names = []string{
	"出口 IP", "哔哩哔哩大陆", "哔哩哔哩港澳台", "ChatGPT Web", "Claude", "Gemini",
	"Netflix", "Prime Video", "Spotify", "TikTok", "YouTube Premium", "Bahamut Anime",
}

// UA 用常见浏览器标识，部分站点对非浏览器直接返回错误页。
const UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"

type checker func(ctx context.Context, c *http.Client) Item

var checkers = map[string]checker{
	"出口 IP": checkExitIP,
	"哔哩哔哩大陆": func(ctx context.Context, c *http.Client) Item {
		return checkBilibili(ctx, c, "哔哩哔哩大陆", bilibiliCN)
	},
	"哔哩哔哩港澳台": func(ctx context.Context, c *http.Client) Item {
		return checkBilibili(ctx, c, "哔哩哔哩港澳台", bilibiliHKTW)
	},
	"ChatGPT Web":     checkChatGPT,
	"Claude":          checkClaude,
	"Gemini":          checkGemini,
	"Netflix":         checkNetflix,
	"Prime Video":     checkPrimeVideo,
	"Spotify":         checkSpotify,
	"TikTok":          checkTikTok,
	"YouTube Premium": checkYouTube,
	"Bahamut Anime":   checkBahamut,
}

// Run 并发测试 names（为空测全部），每项最多 20 秒。
func Run(ctx context.Context, c *http.Client, names []string) []Item {
	if len(names) == 0 {
		names = Names
	}
	out := make([]Item, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		fn, ok := checkers[n]
		if !ok {
			out[i] = Item{Name: n, Status: Failed, Detail: "未知的测试项", LatencyMS: -1}
			continue
		}
		wg.Add(1)
		go func(i int, n string, fn checker) {
			defer wg.Done()
			started := time.Now()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			it := fn(cctx, c)
			it.LatencyMS = time.Since(started).Milliseconds()
			it.Name = n
			it.Region = strings.ToUpper(strings.TrimSpace(it.Region))
			it.Checked = time.Now().Format("2006-01-02 15:04:05")
			out[i] = it
		}(i, n, fn)
	}
	wg.Wait()
	return out
}

// ---------------------------------------------------------------------------
// 请求工具
// ---------------------------------------------------------------------------

type page struct {
	status   int
	body     string
	location string // 不跟随跳转时的 Location
	finalURL string
}

func get(ctx context.Context, c *http.Client, url string, follow bool, header ...string) (page, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return page{}, err
	}
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	cl := c
	if !follow {
		cp := *c
		cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		cl = &cp
	}
	resp, err := cl.Do(req)
	if err != nil {
		return page{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return page{status: resp.StatusCode, body: string(b), location: resp.Header.Get("Location"), finalURL: resp.Request.URL.String()}, nil
}

// traceLoc Cloudflare 的 /cdn-cgi/trace 里取 loc=XX（以及 ip=）。
func traceLoc(ctx context.Context, c *http.Client, url string) (loc, ip string, ok bool) {
	p, err := get(ctx, c, url, true)
	if err != nil {
		return "", "", false
	}
	for _, ln := range strings.Split(p.body, "\n") {
		ln = strings.TrimSpace(ln)
		if v, found := strings.CutPrefix(ln, "loc="); found {
			loc = v
		}
		if v, found := strings.CutPrefix(ln, "ip="); found {
			ip = v
		}
	}
	return loc, ip, loc != ""
}

// quotedField 取 "key":"value" 里的 value。
func quotedField(body, key string) string {
	_, rest, ok := strings.Cut(body, `"`+key+`"`)
	if !ok {
		return ""
	}
	_, rest, ok = strings.Cut(rest, ":")
	if !ok {
		return ""
	}
	rest = strings.TrimLeft(rest, " \t")
	if !strings.HasPrefix(rest, `"`) {
		return ""
	}
	v, _, _ := strings.Cut(rest[1:], `"`)
	return v
}

func failed(detail string) Item { return Item{Status: Failed, Detail: detail} }

// ---------------------------------------------------------------------------
// 各项
// ---------------------------------------------------------------------------

func checkExitIP(ctx context.Context, c *http.Client) Item {
	loc, ip, ok := traceLoc(ctx, c, "https://1.1.1.1/cdn-cgi/trace")
	if !ok {
		return failed("连不上")
	}
	return Item{Status: Yes, Region: loc, Detail: ip}
}

const (
	bilibiliCN   = "https://api.bilibili.com/pgc/player/web/playurl?avid=82846771&qn=0&type=&otype=json&ep_id=307247&fourk=1&fnver=0&fnval=16&module=bangumi"
	bilibiliHKTW = "https://api.bilibili.com/pgc/player/web/playurl?avid=18281381&cid=29892777&qn=0&type=&otype=json&ep_id=183799&fourk=1&fnver=0&fnval=16&module=bangumi"
)

func checkBilibili(ctx context.Context, c *http.Client, _ string, url string) Item {
	p, err := get(ctx, c, url, true)
	if err != nil {
		return failed("连不上")
	}
	var r struct {
		Code *int `json:"code"`
	}
	if json.Unmarshal([]byte(p.body), &r) != nil || r.Code == nil {
		return failed("返回异常")
	}
	switch *r.Code {
	case 0:
		return Item{Status: Yes}
	case -10403:
		return Item{Status: No}
	}
	return failed("返回码 " + itoa(*r.Code))
}

func checkChatGPT(ctx context.Context, c *http.Client) Item {
	loc, _, _ := traceLoc(ctx, c, "https://chat.openai.com/cdn-cgi/trace")
	p, err := get(ctx, c, "https://api.openai.com/compliance/cookie_requirements", true)
	if err != nil {
		return Item{Status: Failed, Region: loc, Detail: "连不上"}
	}
	if strings.Contains(strings.ToLower(p.body), "unsupported_country") {
		return Item{Status: No, Region: loc, Detail: "所在地区不支持"}
	}
	return Item{Status: Yes, Region: loc}
}

var claudeBlocked = map[string]bool{"AF": true, "BY": true, "CN": true, "CU": true, "HK": true, "IR": true, "KP": true, "MO": true, "RU": true, "SY": true}

func checkClaude(ctx context.Context, c *http.Client) Item {
	loc, _, ok := traceLoc(ctx, c, "https://claude.ai/cdn-cgi/trace")
	if !ok {
		return failed("连不上")
	}
	loc = strings.ToUpper(loc)
	if claudeBlocked[loc] {
		return Item{Status: No, Region: loc}
	}
	return Item{Status: Yes, Region: loc}
}

var geminiBlocked = map[string]bool{"CHN": true, "RUS": true, "BLR": true, "CUB": true, "IRN": true, "PRK": true, "SYR": true, "HKG": true, "MAC": true}
var rxGemini = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)

func checkGemini(ctx context.Context, c *http.Client) Item {
	p, err := get(ctx, c, "https://gemini.google.com", true)
	if err != nil {
		return failed("连不上")
	}
	m := rxGemini.FindStringSubmatch(p.body)
	if m == nil {
		return failed("页面异常")
	}
	if geminiBlocked[m[1]] {
		return Item{Status: No, Region: m[1]}
	}
	return Item{Status: Yes, Region: m[1]}
}

func checkNetflix(ctx context.Context, c *http.Client) Item {
	// 先问 fast.com（Netflix 自家测速）：能拿到 CDN 就算支持，并给出地区
	if token := strings.TrimSpace(os.Getenv("XT_FAST_COM_TOKEN")); token != "" {
		p, err := get(ctx, c, "https://api.fast.com/netflix/speedtest/v2?https=true&token="+url.QueryEscape(token)+"&urlCount=5", true)
		if err == nil {
			if p.status == http.StatusForbidden {
				return Item{Status: No, Detail: "IP 被 Netflix 封禁"}
			}
			var r struct {
				Targets []struct {
					Location struct {
						Country string `json:"country"`
					} `json:"location"`
				} `json:"targets"`
			}
			if json.Unmarshal([]byte(p.body), &r) == nil && len(r.Targets) > 0 && r.Targets[0].Location.Country != "" {
				return Item{Status: Yes, Region: r.Targets[0].Location.Country}
			}
		}
	}
	// 再看两部片子：都 404 只有自制剧，403 不支持
	s1, e1 := get(ctx, c, "https://www.netflix.com/title/81280792", false)
	s2, e2 := get(ctx, c, "https://www.netflix.com/title/70143836", false)
	if e1 != nil || e2 != nil {
		return failed("连不上")
	}
	switch {
	case s1.status == 404 && s2.status == 404:
		return Item{Status: Original, Detail: "仅自制剧"}
	case s1.status == 403 || s2.status == 403:
		return Item{Status: No}
	case s1.status == 200 || s1.status == 301 || s2.status == 200 || s2.status == 301:
		region := "US"
		if r, err := get(ctx, c, "https://www.netflix.com/title/80018499", false); err == nil {
			if parts := strings.Split(r.location, "/"); len(parts) > 3 && parts[3] != "" {
				region = strings.SplitN(parts[3], "-", 2)[0]
			}
		}
		return Item{Status: Yes, Region: region}
	}
	return failed("状态码 " + itoa(s1.status) + "/" + itoa(s2.status))
}

func checkPrimeVideo(ctx context.Context, c *http.Client) Item {
	p, err := get(ctx, c, "https://www.primevideo.com", true)
	if err != nil {
		return failed("连不上")
	}
	if strings.Contains(p.body, "isServiceRestricted") {
		return Item{Status: No, Detail: "所在地区不提供服务"}
	}
	if r := quotedField(p.body, "currentTerritory"); r != "" {
		return Item{Status: Yes, Region: r}
	}
	return failed("页面异常")
}

func checkSpotify(ctx context.Context, c *http.Client) Item {
	p, err := get(ctx, c, "https://www.spotify.com/api/content/v1/country-selector?platform=web&format=json", true)
	if err != nil {
		return failed("连不上")
	}
	if st := restricted(p.status); st != "" {
		return Item{Status: st}
	}
	region := ""
	if seg := pathSegment(p.finalURL); seg != "" && seg != "api" {
		region = strings.SplitN(seg, "-", 2)[0]
	} else {
		region = quotedField(p.body, "countryCode")
	}
	if strings.Contains(strings.ToLower(p.body), "not available in your country") {
		return Item{Status: No, Region: region}
	}
	return Item{Status: Yes, Region: region}
}

func checkTikTok(ctx context.Context, c *http.Client) Item {
	st, region := tiktokPage(ctx, c, "https://www.tiktok.com/cdn-cgi/trace")
	if region == "" || st == Failed {
		st2, region2 := tiktokPage(ctx, c, "https://www.tiktok.com/")
		if st != No {
			st = st2
		}
		if region == "" {
			region = region2
		}
	}
	return Item{Status: st, Region: region}
}

func tiktokPage(ctx context.Context, c *http.Client, url string) (string, string) {
	p, err := get(ctx, c, url, true)
	if err != nil {
		return Failed, ""
	}
	region := strings.SplitN(quotedField(p.body, "region"), "-", 2)[0]
	if st := restricted(p.status); st != "" {
		return st, region
	}
	low := strings.ToLower(p.body)
	for _, s := range []string{"access denied", "not available in your region", "tiktok is not available"} {
		if strings.Contains(low, s) {
			return No, region
		}
	}
	return Yes, region
}

func checkYouTube(ctx context.Context, c *http.Client) Item {
	p, err := get(ctx, c, "https://www.youtube.com/premium?hl=en", true)
	if err != nil {
		return failed("连不上")
	}
	region := ""
	for _, k := range []string{"GL", "countryCode", "country_code"} {
		if region = quotedField(p.body, k); region != "" {
			break
		}
	}
	low := strings.ToLower(p.body)
	for _, s := range []string{"youtube premium is not available in your country", "premium is not available in your country", "premium is not available in your region"} {
		if strings.Contains(low, s) {
			return Item{Status: No, Region: region}
		}
	}
	if p.status >= 200 && p.status < 300 {
		for _, s := range []string{"youtube premium", "ad-free", `"browseid":"spunlimited"`} {
			if strings.Contains(low, s) {
				return Item{Status: Yes, Region: region}
			}
		}
	}
	return Item{Status: Failed, Region: region, Detail: "页面异常"}
}

func checkBahamut(ctx context.Context, c *http.Client) Item {
	p, err := get(ctx, c, "https://ani.gamer.com.tw/ajax/getdeviceid.php", true)
	if err != nil {
		return failed("连不上")
	}
	var d struct {
		DeviceID string `json:"deviceid"`
	}
	if json.Unmarshal([]byte(p.body), &d) != nil || d.DeviceID == "" {
		return failed("返回异常")
	}
	t, err := get(ctx, c, "https://ani.gamer.com.tw/ajax/token.php?adID=89422&sn=37783&device="+d.DeviceID, true)
	if err != nil || !strings.Contains(t.body, "animeSn") {
		return Item{Status: No}
	}
	region := ""
	if h, err := get(ctx, c, "https://ani.gamer.com.tw/", true); err == nil {
		if _, rest, ok := strings.Cut(h.body, `data-geo="`); ok {
			region, _, _ = strings.Cut(rest, `"`)
		}
	}
	return Item{Status: Yes, Region: region}
}

// restricted 403/451 不支持，其他非 2xx 失败，2xx 返回空串。
func restricted(status int) string {
	switch {
	case status == http.StatusForbidden || status == http.StatusUnavailableForLegalReasons:
		return No
	case status < 200 || status >= 300:
		return Failed
	}
	return ""
}

func pathSegment(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	_, path, ok := strings.Cut(u, "/")
	if !ok {
		return ""
	}
	seg, _, _ := strings.Cut(path, "/")
	seg, _, _ = strings.Cut(seg, "?")
	return seg
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
