package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.1.0", "2.0.0", 1},
		{"2.1.0", "2.1.0", 0},
		{"2.0.9", "2.1.0", -1},
		{"2.10.0", "2.9.9", 1},
		{"3.0", "2.9.9", 1},
		{"", "1.0.0", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestMeshBetaUpdaterKeepsChannelAndAuthentication(t *testing.T) {
	for _, current := range []string{"1.2.11", "CS1.3.0"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("app") != "meshhelper" || r.URL.Query().Get("auth") != "1" {
				t.Error("app/auth lost", r.URL)
			}
			want := ""
			if current == "CS1.3.0" {
				want = "beta"
			}
			if r.URL.Query().Get("channel") != want {
				t.Error("channel mismatch", r.URL)
			}
			json.NewEncoder(w).Encode(map[string]any{"success": true, "setup": map[string]any{"version": "CS1.3.1", "url": "https://example.invalid/api/pkg/test.exe", "sha256": "fixture"}})
		}))
		info, err := CheckAppAuth(server.URL, "meshhelper", current, time.Second)
		server.Close()
		if err != nil || info == nil || info.Version != "CS1.3.1" {
			t.Fatal(info, err)
		}
	}
}

func TestCheckXTBoxRequiresMatchingChannel(t *testing.T) {
	for _, tc := range []struct {
		requested string
		returned  string
	}{
		{"stable", "stable"},
		{"beta", "beta"},
		{"stable", "beta"},
		{"beta", "stable"},
		{"stable", ""},
	} {
		t.Run(tc.requested+"/"+tc.returned, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/assist/latest" || r.URL.Query().Get("app") != "xtbox" || r.URL.Query().Get("channel") != tc.requested {
					t.Errorf("unexpected update URL: %s", r.URL)
				}
				json.NewEncoder(w).Encode(apiResp{
					Success: true,
					Channel: tc.returned,
					Setup:   &Info{Version: "2.2.4", URL: "https://example.invalid/box.exe", SHA256: "fixture"},
				})
			}))
			defer server.Close()
			info, err := CheckXTBox(server.URL, tc.requested, "2.2.3", time.Second)
			if tc.requested == tc.returned {
				if err != nil || info == nil || info.Version != "2.2.4" {
					t.Fatalf("expected update, got %v, %v", info, err)
				}
			} else if err == nil || info != nil {
				t.Fatalf("expected channel mismatch, got %v, %v", info, err)
			}
		})
	}
}

// newManifestServer 起一个模拟面板：/api/assist/latest 返回 portable 清单，
// /downloads/tool.exe 返回 payload。
func newManifestServer(t *testing.T, version string, payload []byte, wrongHash bool) *httptest.Server {
	t.Helper()
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	if wrongHash {
		hash = "0000000000000000000000000000000000000000000000000000000000000000"
	}
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/api/assist/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"version": version,
			"portable": map[string]interface{}{
				"version": version,
				"url":     srv.URL + "/downloads/tool-" + version + ".exe",
				"sha256":  hash,
				"size":    len(payload),
			},
		})
	})
	mux.HandleFunc("/downloads/", func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	})
	srv = httptest.NewServer(mux)
	return srv
}

func TestCheckNewerVersion(t *testing.T) {
	srv := newManifestServer(t, "2.2.0", []byte("new exe bytes"), false)
	defer srv.Close()

	info, err := Check(srv.URL, "portable", "2.1.0", 2*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info == nil || info.Version != "2.2.0" {
		t.Fatalf("want 2.2.0 got %+v", info)
	}
}

func TestCheckRejectsSameAndOlder(t *testing.T) {
	srv := newManifestServer(t, "2.1.0", []byte("x"), false)
	defer srv.Close()

	for _, current := range []string{"2.1.0", "9.9.9"} {
		info, err := Check(srv.URL, "portable", current, 2*time.Second)
		if err != nil {
			t.Fatalf("Check(current=%s): %v", current, err)
		}
		if info != nil {
			t.Errorf("current=%s 不应提示更新，got %+v", current, info)
		}
	}
}

func TestCheckMissingChannel(t *testing.T) {
	srv := newManifestServer(t, "2.2.0", []byte("x"), false)
	defer srv.Close()

	info, err := Check(srv.URL, "setup", "2.1.0", 2*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info != nil {
		t.Errorf("清单无 setup 通道时应返回 nil，got %+v", info)
	}
}

// TestCheckThirdParty 第三方安装包（ZeroTier / 品茗盒子）取值：
// 清单里有该项就返回，缺项按「管理员未发布」返回 (nil, nil) 而不是报错。
func TestCheckThirdParty(t *testing.T) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/api/assist/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"version": "2.4.0",
			"box": map[string]interface{}{
				"version": "2.0.0.1416",
				"url":     srv.URL + "/downloads/PinmingBox-2.0.0.1416.exe",
				"sha256":  "cb1bba1fa3a3ebd0459e40dc51153b0aa8bcff3627ecdf2a10e350cd963908da",
				"size":    154316696,
			},
			"lockConfigTool": map[string]interface{}{
				"version": "1.0.0",
				"url":     srv.URL + "/downloads/%E6%96%B0%E5%8A%A0%E5%AF%86%E9%94%81%E5%AE%A2%E6%88%B7%E7%AB%AF%E9%85%8D%E7%BD%AE%E7%A8%8B%E5%BA%8F.exe",
				"sha256":  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				"size":    2500000,
			},
		})
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	box, err := CheckBox(srv.URL, 2*time.Second)
	if err != nil {
		t.Fatalf("CheckBox: %v", err)
	}
	if box == nil || box.Version != "2.0.0.1416" {
		t.Fatalf("want box 2.0.0.1416 got %+v", box)
	}

	zt, err := CheckZeroTier(srv.URL, 2*time.Second)
	if err != nil {
		t.Fatalf("CheckZeroTier: %v", err)
	}
	if zt != nil {
		t.Errorf("清单无 zerotier 项时应返回 nil，got %+v", zt)
	}

	tool, err := CheckLockConfigTool(srv.URL, 2*time.Second)
	if err != nil {
		t.Fatalf("CheckLockConfigTool: %v", err)
	}
	if tool == nil || tool.Version != "1.0.0" {
		t.Fatalf("want lockConfigTool 1.0.0 got %+v", tool)
	}
}

func TestDownloadVerifiesSha256(t *testing.T) {
	payload := []byte("this is the new exe")
	srv := newManifestServer(t, "2.2.0", payload, false)
	defer srv.Close()

	info, err := Check(srv.URL, "portable", "2.1.0", 2*time.Second)
	if err != nil || info == nil {
		t.Fatalf("Check: info=%v err=%v", info, err)
	}

	dir := t.TempDir()
	var lastDone, lastTotal int64
	path, err := Download(info, dir, 5*time.Second, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != string(payload) {
		t.Errorf("下载内容不一致")
	}
	if filepath.Base(path) != "tool-2.2.0.exe" {
		t.Errorf("文件名 got %s", filepath.Base(path))
	}
	if lastDone != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Errorf("进度 done=%d total=%d want %d", lastDone, lastTotal, len(payload))
	}
}

func TestDownloadRejectsBadHash(t *testing.T) {
	srv := newManifestServer(t, "2.2.0", []byte("evil bytes"), true)
	defer srv.Close()

	info, err := Check(srv.URL, "portable", "2.1.0", 2*time.Second)
	if err != nil || info == nil {
		t.Fatalf("Check: info=%v err=%v", info, err)
	}

	dir := t.TempDir()
	if _, err := Download(info, dir, 5*time.Second, nil); err == nil {
		t.Fatal("哈希不符必须报错")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("校验失败后不应留下文件: %v", entries)
	}
}

func TestBetaNumericVersionOrder(t *testing.T) {
	if CompareVersions("CS1.0.10", "CS1.0.9") <= 0 {
		t.Fatal("beta versions must compare numerically")
	}
	if CompareVersions("CS1.0.1", "1.0.1") != 0 {
		t.Fatal("CS prefix must not change numeric value")
	}
}

// TestCheckAppRejectsNon200 面板 nginx 把 404 转回默认清单时，状态码仍是 404、内容却是别的程序：不能当成新版本。
func TestCheckAppRejectsNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "setup": map[string]any{
			"version": "3.2.9", "url": "https://example.com/XT远程修复助手-Setup-3.2.9.exe", "sha256": "ab", "size": 1}})
	}))
	defer srv.Close()

	info, err := CheckApp(srv.URL, "meshhelper", "1.0.0", 2*time.Second)
	if err == nil || info != nil {
		t.Fatalf("非 200 的清单不应被采用，got %+v, %v", info, err)
	}
}
