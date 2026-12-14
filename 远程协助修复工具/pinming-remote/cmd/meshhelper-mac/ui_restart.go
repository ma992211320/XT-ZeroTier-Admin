package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type uiConfig struct{ Host, Token, CacheDir string }

func resumeUI() error {
	if os.Geteuid() == 0 {
		return errors.New("管理页面不能以 root 运行")
	}
	lf, lock, input, ready := os.NewFile(3, "listener"), os.NewFile(4, "ui-lock"), os.NewFile(5, "ui-config"), os.NewFile(6, "ui-ready")
	defer lf.Close()
	defer lock.Close()
	defer input.Close()
	defer ready.Close()
	var cfg uiConfig
	if e := json.NewDecoder(io.LimitReader(input, 8192)).Decode(&cfg); e != nil {
		return e
	}
	cache, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	if cfg.CacheDir != filepath.Join(cache, "XTMeshMac") || len(cfg.Token) != 64 {
		return errors.New("更新后的管理会话信息不正确")
	}
	l, e := net.FileListener(lf)
	if e != nil {
		return e
	}
	defer l.Close()
	if l.Addr().String() != cfg.Host || !strings.HasPrefix(cfg.Host, "127.0.0.1:") {
		return errors.New("接续的管理端口不正确")
	}
	return serveUI(l, lock, cfg, ready)
}

func serveUI(l net.Listener, lock *os.File, cfg uiConfig, ready *os.File) error {
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 330 * time.Second, MaxHeaderBytes: 8192}
	restart := func(exe, version string) error {
		tcp, ok := l.(*net.TCPListener)
		if !ok {
			return errors.New("管理端口不支持接续")
		}
		listener, e := tcp.File()
		if e != nil {
			return e
		}
		defer listener.Close()
		input, writer, e := os.Pipe()
		if e != nil {
			return e
		}
		defer input.Close()
		defer writer.Close()
		reader, notify, e := os.Pipe()
		if e != nil {
			return e
		}
		defer reader.Close()
		defer notify.Close()
		logfile, e := os.OpenFile(filepath.Join(cfg.CacheDir, "ui.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer logfile.Close()
		cmd := exec.Command(exe, "--restart-ui")
		cmd.ExtraFiles = []*os.File{listener, lock, input, notify}
		cmd.Stdout, cmd.Stderr = logfile, logfile
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if e = cmd.Start(); e != nil {
			return e
		}
		_ = input.Close()
		_ = notify.Close()
		if e = json.NewEncoder(writer).Encode(cfg); e != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return e
		}
		_ = writer.Close()
		ch := make(chan error, 1)
		go func() {
			var msg struct {
				Version string `json:"version"`
			}
			e := json.NewDecoder(reader).Decode(&msg)
			if e == nil && msg.Version != version {
				e = fmt.Errorf("重启后的版本为 %s，预期 %s", msg.Version, version)
			}
			ch <- e
		}()
		select {
		case e = <-ch:
		case <-time.After(15 * time.Second):
			e = errors.New("新管理页面未在 15 秒内就绪")
		}
		if e != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return e
		}
		_ = cmd.Process.Release()
		go func() {
			time.Sleep(300 * time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = server.Shutdown(ctx)
		}()
		return nil
	}
	server.Handler = uiServer{host: cfg.Host, token: cfg.Token, updates: newUpdateManager(restart)}
	if ready != nil {
		go func() { _ = json.NewEncoder(ready).Encode(map[string]string{"version": AppVersion}); _ = ready.Close() }()
	}
	e := server.Serve(l)
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
