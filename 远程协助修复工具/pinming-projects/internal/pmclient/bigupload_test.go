package pmclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pinming-projects/internal/srv"
	"pinming-projects/internal/store"
)

// 大文件端到端：真实 HTTP 栈 + 真实 Store 落盘，储存端与用户端在同一进程，
// 采样进程 RSS 峰值，证明内存占用与文件大小无关。默认跳过：
//
//	XT_BIG_UPLOAD_MB=5120 go test ./internal/pmclient/ -run BigUpload -v -timeout 60m
//
// XT_BIG_UPLOAD_DIR 可指定放源文件和储存端根目录的位置（要留 2 倍文件大小的空间）。
func TestBigUploadEndToEnd(t *testing.T) {
	mb, _ := strconv.Atoi(os.Getenv("XT_BIG_UPLOAD_MB"))
	if mb <= 0 {
		t.Skip("设置 XT_BIG_UPLOAD_MB 才跑大文件测试")
	}
	base := os.Getenv("XT_BIG_UPLOAD_DIR")
	if base == "" {
		base = t.TempDir()
	} else {
		var err error
		if base, err = os.MkdirTemp(base, "xt-big-*"); err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(base)
	}
	size := int64(mb) << 20

	// 源文件：随机内容（像视频/压缩包），边写边算哈希
	src := filepath.Join(base, "大文件.mp4")
	wantSum := writeRandomFile(t, src, size)
	t.Logf("源文件 %d MB 已生成", mb)

	st, err := store.Open(filepath.Join(base, "root"))
	if err != nil {
		t.Fatal(err)
	}
	scanDir := filepath.Join(base, "扫描")
	os.MkdirAll(scanDir, 0o755)
	sh, err := st.CreateScanShare("扫描", scanDir)
	if err != nil {
		t.Fatal(err)
	}
	s := srv.New(srv.Config{Store: st, Version: "test", AdminToken: "ADMIN"})
	s.SetListenIP("127.0.0.1")
	hs := httptest.NewServer(s.Routes())
	defer hs.Close()

	secret := store.NewSecret()
	body, _ := json.Marshal(map[string]any{"deviceId": "dev1", "machine": "PC", "user": "u", "secret": secret})
	resp, err := http.Post(hs.URL+"/api/register", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := st.SetDeviceStatus("dev1", "approved", ""); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPerms("dev1", map[string]store.Perm{sh.ID: {Upload: true, Download: true}}); err != nil {
		t.Fatal(err)
	}
	host, portS, _ := net.SplitHostPort(strings.TrimPrefix(hs.URL, "http://"))
	port, _ := strconv.Atoi(portS)
	c := New(&Config{Host: host, Port: port, DeviceID: "dev1", Secret: secret})

	// 采样 RSS 峰值
	var peak atomic.Int64
	stop := make(chan struct{})
	go func() {
		for {
			if v := rssKB(); v > peak.Load() {
				peak.Store(v)
			}
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	startRSS := rssKB()

	var doneStart time.Time
	begin := time.Now()
	err = c.UploadFile(context.Background(), src, UploadTarget{ShareID: sh.ID}, "big", func(p Progress) {
		if strings.HasPrefix(p.Message, "正在校验并入库") && doneStart.IsZero() {
			doneStart = time.Now()
		}
	})
	close(stop)
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	total := time.Since(begin)
	doneDur := time.Since(doneStart)
	os.Remove(src) // 腾空间

	dest := filepath.Join(scanDir, "大文件.mp4")
	gotSum := fileSum(t, dest)
	if gotSum != wantSum {
		t.Fatalf("落盘内容不一致")
	}
	if left, _ := os.ReadDir(filepath.Join(base, "root", store.SysDir, store.QuarantDir)); len(left) > 0 {
		t.Errorf("隔离区应已清空，还剩 %d 项", len(left))
	}
	t.Logf("文件 %d MB：总耗时 %s，其中「校验并入库」%s（旧版用户端 30 秒即超时）",
		mb, total.Round(time.Second), doneDur.Round(time.Second))
	t.Logf("进程内存 RSS：开始 %d MB，峰值 %d MB（储存端 + 用户端同一进程）", startRSS>>10, peak.Load()>>10)
	if peak.Load()-startRSS > 300<<10 {
		t.Errorf("上传期间内存增长超过 300 MB")
	}
}

func writeRandomFile(t *testing.T, path string, size int64) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	w := bufio.NewWriterSize(io.MultiWriter(f, h), 1<<20)
	r := rand.New(rand.NewSource(1))
	buf := make([]byte, 4<<20)
	for left := size; left > 0; {
		n := int64(len(buf))
		if left < n {
			n = left
		}
		r.Read(buf[:n])
		if _, err := w.Write(buf[:n]); err != nil {
			t.Fatal(err)
		}
		left -= n
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func fileSum(t *testing.T, path string) string {
	t.Helper()
	s, err := hashFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// rssKB 当前进程常驻内存（Linux /proc），拿不到返回 0。
func rssKB() int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				n, _ := strconv.ParseInt(f[1], 10, 64)
				return n
			}
		}
	}
	return 0
}
