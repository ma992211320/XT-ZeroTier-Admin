package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"pinming-projects/internal/license"
)

func TestStartupReportRetriesWithoutDatabase(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	const install, refresh, admin = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "test-refresh-secret", "test-admin-secret"
	if err := license.Save("", &license.File{InstallID: install, RefreshToken: refresh, Ticket: license.Ticket{InstallID: install}}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var received []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/desktop/software/startup-status" {
			t.Errorf("错误的上报接口: %s", r.URL.Path)
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		received = append(received, body)
		if len(received) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"ok":false,"message":"test offline"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":{"state":"running"}}`))
	}))
	defer srv.Close()
	bs := &Bootstrap{Root: filepath.Join(t.TempDir(), "打不开的项目库"), PanelBase: srv.URL, AdminToken: admin}
	reportStartupStatus(bs, "failed", "database", "Access denied "+admin+" "+refresh)
	pending, err := os.ReadFile(startupReportsPath())
	if err != nil {
		t.Fatal("首次上报失败必须持久保存: ", err)
	}
	if strings.Contains(string(pending), admin) || strings.Contains(string(pending), refresh) {
		t.Fatal("待上报原因不应保存令牌")
	}
	reportStartupStatus(bs, "recovered", "listen", "已自动恢复")
	if _, err := os.Stat(startupReportsPath()); !os.IsNotExist(err) {
		t.Fatalf("成功后应清理待上报队列: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 3 || received[1]["state"] != "failed" || received[2]["state"] != "recovered" {
		t.Fatalf("应先补报失败，再报恢复: %v", received)
	}
	for _, body := range received {
		if body["install_id"] != install || body["refresh_token"] != refresh {
			t.Fatal("上报应使用本机授权备份独立鉴权")
		}
		if strings.Contains(body["reason"], admin) || strings.Contains(body["reason"], refresh) {
			t.Fatal("原因中不应发送令牌")
		}
	}
	if _, err := os.Stat(bs.Root); !os.IsNotExist(err) {
		t.Fatal("启动失败上报不应依赖或创建项目库")
	}
}
