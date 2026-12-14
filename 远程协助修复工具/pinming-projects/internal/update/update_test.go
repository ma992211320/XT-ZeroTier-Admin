package update

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// manifestServer 起一个假面板，/api/projects/latest 返回给定清单，
// /downloads/... 返回给定内容。
func manifestServer(t *testing.T, payload string, blob []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/projects/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(payload))
	})
	mux.HandleFunc("/downloads/pkg.exe", func(w http.ResponseWriter, _ *http.Request) {
		w.Write(blob)
	})
	return httptest.NewServer(mux)
}

func TestCheckPicksChannelEditionAndRejectsDowngrade(t *testing.T) {
	payload := `{"success":true,
		"storage":{"setup":{"version":"2.0.0","url":"http://x/downloads/a.exe","sha256":"aa","size":1},
		           "portable":{"version":"2.1.0","url":"http://x/downloads/ap.exe","sha256":"ap","size":2}},
		"client":{"setup":{"version":"1.5.0","url":"http://x/downloads/b.exe","sha256":"bb","size":3},
		          "portable":{"version":"1.6.0","url":"http://x/downloads/bp.exe","sha256":"bp","size":4}}}`
	srv := manifestServer(t, payload, nil)
	defer srv.Close()

	info, err := Check(srv.URL, ChannelStorage, EditionSetup, "1.0.0", 5*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info == nil || info.Version != "2.0.0" {
		t.Fatalf("储存端安装版应拿到 2.0.0，实际 %+v", info)
	}

	info, err = Check(srv.URL, ChannelStorage, EditionPortable, "1.0.0", 5*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info == nil || info.Version != "2.1.0" {
		t.Fatalf("储存端绿色版应拿到 2.1.0，实际 %+v", info)
	}

	info, err = Check(srv.URL, ChannelClient, EditionSetup, "1.0.0", 5*time.Second)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info == nil || info.Version != "1.5.0" {
		t.Fatalf("用户端安装版应拿到 1.5.0，实际 %+v", info)
	}

	for _, cur := range []string{"2.0.0", "2.1.0"} {
		info, err = Check(srv.URL, ChannelStorage, EditionSetup, cur, 5*time.Second)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if info != nil {
			t.Fatalf("当前 %s 时安装版不该有更新，却拿到 %s", cur, info.Version)
		}
	}
}

func TestCheckHandlesMissingChannelAndFailure(t *testing.T) {
	srv := manifestServer(t, `{"success":true,"storage":{"setup":{"version":"2.0.0","url":"u","sha256":"s"}}}`, nil)
	defer srv.Close()
	info, err := Check(srv.URL, ChannelClient, EditionPortable, "1.0.0", 5*time.Second)
	if err != nil || info != nil {
		t.Fatalf("缺渠道应返回 (nil,nil)，实际 (%+v,%v)", info, err)
	}

	info, err = Check(srv.URL, ChannelStorage, EditionPortable, "1.0.0", 5*time.Second)
	if err != nil || info != nil {
		t.Fatalf("缺形态应返回 (nil,nil)，实际 (%+v,%v)", info, err)
	}

	bad := manifestServer(t, `{"success":false,"message":"暂无可用版本"}`, nil)
	defer bad.Close()
	if _, err := Check(bad.URL, ChannelStorage, EditionSetup, "1.0.0", 5*time.Second); err == nil {
		t.Fatal("success=false 应返回错误")
	}
}

func TestDownloadVerifiesHash(t *testing.T) {
	blob := []byte("这是一个安装包")
	sum := sha256.Sum256(blob)
	good := hex.EncodeToString(sum[:])

	srv := manifestServer(t, `{"success":true}`, blob)
	defer srv.Close()
	dir := t.TempDir()

	var lastDone, lastTotal int64
	path, err := Download(&Info{
		Version: "1.0.0",
		URL:     srv.URL + "/downloads/pkg.exe",
		SHA256:  strings.ToUpper(good), // 大小写不该影响校验
		Size:    int64(len(blob)),
	}, dir, 10*time.Second, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if filepath.Base(path) != "pkg.exe" {
		t.Fatalf("落盘文件名应是 pkg.exe，实际 %s", path)
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(blob) {
		t.Fatal("下载内容与源文件不一致")
	}
	if lastDone != int64(len(blob)) || lastTotal != int64(len(blob)) {
		t.Fatalf("进度回调应报满，实际 %d/%d", lastDone, lastTotal)
	}
	// 校验通过后不该残留 .part
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatal("成功后不应残留 .part 文件")
	}
}

func TestDownloadRejectsTamperedFile(t *testing.T) {
	srv := manifestServer(t, `{"success":true}`, []byte("被替换过的内容"))
	defer srv.Close()
	dir := t.TempDir()

	_, err := Download(&Info{
		URL:    srv.URL + "/downloads/pkg.exe",
		SHA256: strings.Repeat("0", 64),
	}, dir, 10*time.Second, nil)
	if err == nil {
		t.Fatal("sha256 不符必须报错，否则等于允许下发任意可执行文件")
	}
	// 坏文件不能留在盘上，避免安装器误用
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("校验失败后目录应为空，实际 %v", entries)
	}
}

func TestCheckZeroTierReadsManifestField(t *testing.T) {
	payload := `{"success":true,"zerotier":{"version":"1.16.2","url":"http://x/downloads/ZeroTierOne-1.16.2.msi","sha256":"ab","size":9}}`
	srv := manifestServer(t, payload, nil)
	defer srv.Close()
	info, err := CheckZeroTier(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatalf("CheckZeroTier: %v", err)
	}
	if info == nil || info.Version != "1.16.2" || info.SHA256 != "ab" {
		t.Fatalf("应读到 zerotier 字段，实际 %+v", info)
	}

	empty := manifestServer(t, `{"success":true,"storage":{"setup":{"version":"1.0.0","url":"u","sha256":"s"}}}`, nil)
	defer empty.Close()
	info, err = CheckZeroTier(empty.URL, 5*time.Second)
	if err != nil || info != nil {
		t.Fatalf("未发布应返回 (nil,nil)，实际 (%+v,%v)", info, err)
	}
}

func TestResolveSkipsSecondLookup(t *testing.T) {
	memo = checkMemo{}
	hits := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/projects/latest", func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"client":{"setup":{"version":"1.0.52","url":"http://x/a.exe","sha256":"aa","size":3}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	info, err := Check(srv.URL, ChannelClient, EditionSetup, "1.0.51", 5*time.Second)
	if err != nil || info == nil || info.Version != "1.0.52" {
		t.Fatalf("Check: %+v %v", info, err)
	}
	again, err := Resolve(srv.URL, ChannelClient, EditionSetup, "1.0.51", 5*time.Second, 30*time.Minute)
	if err != nil || again == nil || again.Version != "1.0.52" {
		t.Fatalf("Resolve: %+v %v", again, err)
	}
	if hits != 1 {
		t.Fatalf("刚查过的版本不应再请求清单，实际 %d 次", hits)
	}

	memo.mu.Lock()
	memo.at = time.Now().Add(-time.Hour)
	memo.mu.Unlock()
	if _, err := Resolve(srv.URL, ChannelClient, EditionSetup, "1.0.51", 5*time.Second, 30*time.Minute); err != nil {
		t.Fatalf("过期后应重新查询: %v", err)
	}
	if hits != 2 {
		t.Fatalf("缓存过期后应再请求一次，实际 %d 次", hits)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"1.10.0", "1.9.0", 1}, // 数字比较，不是字典序
		{"2.0", "2.0.0", 0},    // 段数不齐补 0
		{"2.0.1", "2.0", 1},    //
		{"", "0.0.0", 0},       // 非法版本按 0.0.0
		{"abc", "0.0.0", 0},    //
		{"1.0.0", "abc", 1},    //
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q,%q)=%d，期望 %d", c.a, c.b, got, c.want)
		}
	}
}
