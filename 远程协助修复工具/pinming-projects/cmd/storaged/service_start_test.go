package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupErrorOnlyIncludesCurrentLog(t *testing.T) {
	t.Setenv("ProgramData", t.TempDir())
	path := filepath.Join(filepath.Dir(bootstrapPath()), "storaged.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("旧错误不应显示\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewApp(&Bootstrap{})
	cause := errors.New("服务已停止")
	_, err := a.runServiceAction(func() error {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString("初始化失败: meta.db 拒绝访问\n")
		_ = f.Close()
		return cause
	})
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "meta.db 拒绝访问") || strings.Contains(err.Error(), "旧错误") {
		t.Fatalf("启动错误与当前日志不正确: %v", err)
	}
}

func TestWaitAliveHonorsDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	a := NewApp(&Bootstrap{})
	a.cli.base = srv.URL
	start := time.Now()
	if err := a.waitAlive(30 * time.Millisecond); err == nil {
		t.Fatal("接口未就绪应返回错误")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("探活未遵守截止时间: %s", elapsed)
	}
	if a.cli.http.Timeout != 60*time.Second {
		t.Fatal("探活不应修改共享客户端超时")
	}
}
