package unlock

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeWeb 用一个 TLS 服务假扮所有站点：按 Host + 路径返回预设内容。blocked=true 时模拟出口在不支持的地区。
func fakeWeb(t *testing.T, blocked bool) *http.Client {
	t.Setenv("XT_FAST_COM_TOKEN", "sample-token")
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.Split(r.Host, ":")[0]
		key := host + r.URL.Path
		loc := "JP"
		if blocked {
			loc = "CN"
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/cdn-cgi/trace"):
			fmt.Fprintf(w, "fl=1\nip=203.0.113.11\nloc=%s\n", loc)
		case key == "api.bilibili.com/pgc/player/web/playurl":
			if strings.Contains(r.URL.RawQuery, "avid=18281381") || blocked {
				fmt.Fprint(w, `{"code":-10403}`)
			} else {
				fmt.Fprint(w, `{"code":0}`)
			}
		case key == "api.openai.com/compliance/cookie_requirements":
			if blocked {
				fmt.Fprint(w, `{"error":{"code":"unsupported_country"}}`)
			} else {
				fmt.Fprint(w, `{"cookie_requirements":[]}`)
			}
		case host == "gemini.google.com":
			fmt.Fprintf(w, `x,2,1,200,"%s"y`, map[bool]string{false: "JPN", true: "CHN"}[blocked])
		case key == "api.fast.com/netflix/speedtest/v2":
			if blocked {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"targets":[{"location":{"country":"JP"}}]}`)
		case host == "www.primevideo.com":
			if blocked {
				fmt.Fprint(w, `{"isServiceRestricted":true}`)
			} else {
				fmt.Fprint(w, `{"currentTerritory":"JP"}`)
			}
		case host == "www.spotify.com":
			if blocked {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"countryCode":"JP"}`)
		case host == "www.tiktok.com":
			fmt.Fprint(w, `{"region":"SG-x"}`)
		case host == "www.youtube.com":
			if blocked {
				fmt.Fprint(w, `YouTube Premium is not available in your country "GL":"CN"`)
			} else {
				fmt.Fprint(w, `ad-free "GL":"JP"`)
			}
		case key == "ani.gamer.com.tw/ajax/getdeviceid.php":
			fmt.Fprint(w, `{"deviceid":"abc"}`)
		case key == "ani.gamer.com.tw/ajax/token.php":
			if !blocked {
				fmt.Fprint(w, `{"animeSn":1}`)
			}
		case host == "ani.gamer.com.tw":
			fmt.Fprint(w, `<body data-geo="TW">`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Second}
}

func byName(items []Item) map[string]Item {
	m := map[string]Item{}
	for _, it := range items {
		m[it.Name] = it
	}
	return m
}

func TestSupportedExit(t *testing.T) {
	r := byName(Run(context.Background(), fakeWeb(t, false), nil))
	want := map[string][2]string{
		"出口 IP": {Yes, "JP"}, "哔哩哔哩大陆": {Yes, ""}, "哔哩哔哩港澳台": {No, ""}, "ChatGPT Web": {Yes, "JP"}, "Claude": {Yes, "JP"},
		"Gemini": {Yes, "JPN"}, "Netflix": {Yes, "JP"}, "Prime Video": {Yes, "JP"}, "Spotify": {Yes, "JP"}, "TikTok": {Yes, "SG"},
		"YouTube Premium": {Yes, "JP"}, "Bahamut Anime": {Yes, "TW"},
	}
	for name, w := range want {
		if got := r[name]; got.Status != w[0] || got.Region != w[1] || got.Checked == "" {
			t.Errorf("%s = %+v, want %v", name, got, w)
		}
	}
	if r["出口 IP"].Detail != "203.0.113.11" {
		t.Errorf("exit ip = %q", r["出口 IP"].Detail)
	}
}

func TestBlockedExit(t *testing.T) {
	r := byName(Run(context.Background(), fakeWeb(t, true), nil))
	for _, name := range []string{"哔哩哔哩大陆", "ChatGPT Web", "Claude", "Gemini", "Netflix", "Prime Video", "Spotify", "YouTube Premium", "Bahamut Anime"} {
		if r[name].Status != No {
			t.Errorf("%s = %+v, want no", name, r[name])
		}
	}
}

func TestNetflixOriginalsOnly(t *testing.T) {
	t.Setenv("XT_FAST_COM_TOKEN", "")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Host, "api.fast.com") {
			fmt.Fprint(w, `{"targets":[]}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	c := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, addr)
		},
	}}
	if it := Run(context.Background(), c, []string{"Netflix"})[0]; it.Status != Original {
		t.Fatalf("netflix = %+v", it)
	}
}

func TestUnreachable(t *testing.T) {
	c := &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("down")
	}}}
	for _, it := range Run(context.Background(), c, nil) {
		if it.Status != Failed && it.Status != No {
			t.Errorf("%s should fail when offline, got %+v", it.Name, it)
		}
	}
}

// UNLOCK_LIVE=1 时真的联网测一遍（在服务器上看各接口是否还能解析）。
func TestLive(t *testing.T) {
	if os.Getenv("UNLOCK_LIVE") == "" {
		t.Skip("UNLOCK_LIVE 未设置")
	}
	for _, it := range Run(context.Background(), &http.Client{Timeout: 20 * time.Second}, nil) {
		t.Logf("%-16s %-8s %-4s %s", it.Name, it.Status, it.Region, it.Detail)
	}
}
