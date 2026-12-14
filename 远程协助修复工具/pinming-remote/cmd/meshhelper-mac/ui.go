package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type uiServer struct {
	host, token string
	updates     *updateManager
}

func (u uiServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Host != u.host {
		http.Error(w, "主机名不正确", 403)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-XTMesh-Token")), []byte(u.token)) != 1 {
			http.Error(w, "请从 Mac 应用重新打开管理页面", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+u.host {
			http.Error(w, "请求来源不正确", 403)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api")
		if path == "/version" && r.Method == "GET" {
			jsonReply(w, map[string]string{"version": AppVersion})
			return
		}
		if strings.HasPrefix(path, "/update/") {
			if u.updates == nil {
				http.Error(w, "更新功能未就绪", 503)
				return
			}
			switch {
			case path == "/update/check" && r.Method == "GET":
				s, e := u.updates.check()
				if e != nil {
					http.Error(w, e.Error(), 400)
					return
				}
				jsonReply(w, s)
			case path == "/update/status" && r.Method == "GET":
				jsonReply(w, u.updates.snapshot())
			case path == "/update/start" && r.Method == "POST":
				if e := u.updates.start(); e != nil {
					http.Error(w, e.Error(), 409)
					return
				}
				jsonReply(w, u.updates.snapshot())
			default:
				http.Error(w, "更新接口或方法不正确", 405)
			}
			return
		}
		if path == "/install" {
			if r.Method != "POST" {
				http.Error(w, "不支持的请求", 405)
				return
			}
			if u.updates != nil && u.updates.snapshot().Running {
				http.Error(w, "更新正在进行，请等待完成", 409)
				return
			}
			if b, e := helperCall("GET", "/state", nil); e == nil {
				var current macState
				if json.Unmarshal(b, &current) == nil {
					if cmp, e := compareRelease(current.Version, AppVersion); e == nil && cmp >= 0 {
						if cmp > 0 {
							http.Error(w, "后台版本较新，请先升级应用界面", 409)
						} else {
							jsonReply(w, map[string]bool{"ok": true, "alreadyInstalled": true})
						}
						return
					}
				}
			}
			exe, e := os.Executable()
			if e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			e = installHelperPrivileged(exe)
			if e != nil {
				http.Error(w, "后台服务安装未完成："+e.Error(), 400)
				return
			}
			jsonReply(w, map[string]bool{"ok": true})
			return
		}
		allowed := map[string]string{"/state": "GET", "/diagnostics": "GET", "/login": "POST", "/logout": "POST", "/join": "POST", "/choose": "POST", "/rules": "POST", "/apply": "POST"}
		if allowed[path] != r.Method {
			http.Error(w, "接口或请求方法不正确", 405)
			return
		}
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
		if e != nil {
			http.Error(w, "请求过大", 413)
			return
		}
		data, e := helperCall(r.Method, path, strings.NewReader(string(b)))
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(data)
		return
	}
	name := r.URL.Path
	if name == "/" {
		name = "/index.html"
	}
	if name != "/index.html" && name != "/app.js" && name != "/style.css" {
		http.NotFound(w, r)
		return
	}
	b, e := resources.ReadFile("web" + name)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	switch filepath.Ext(name) {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	_, _ = w.Write(b)
}

func runUI() error {
	if os.Geteuid() == 0 {
		return errors.New("请双击应用打开界面，不要以 sudo 运行界面")
	}
	dir, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	dir = filepath.Join(dir, "XTMeshMac")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	lock, e := os.OpenFile(filepath.Join(dir, "ui.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		b, re := os.ReadFile(filepath.Join(dir, "ui.url"))
		if re != nil {
			return re
		}
		u := strings.TrimSpace(string(b))
		if !strings.HasPrefix(u, "http://127.0.0.1:") {
			return errors.New("管理页面地址不正确")
		}
		_, e = command(10*time.Second, "/usr/bin/open", u)
		return e
	}
	config, reuse := cachedUIConfig(dir)
	var l net.Listener
	if reuse {
		l, e = net.Listen("tcp4", config.Host)
	}
	if l == nil {
		l, e = net.Listen("tcp4", "127.0.0.1:0")
		config = uiConfig{Token: randomToken(), CacheDir: dir}
	}
	if e != nil {
		return e
	}
	defer l.Close()
	config.Host = l.Addr().String()
	address := "http://" + config.Host + "/#" + config.Token
	if e = os.WriteFile(filepath.Join(dir, "ui.url"), []byte(address), 0600); e != nil {
		return e
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		if _, e := command(10*time.Second, "/usr/bin/open", address); e != nil {
			fmt.Println("请在本机浏览器打开：" + address)
		}
	}()
	return serveUI(l, lock, config, nil)
}

func cachedUIConfig(dir string) (uiConfig, bool) {
	b, e := os.ReadFile(filepath.Join(dir, "ui.url"))
	if e != nil {
		return uiConfig{}, false
	}
	u, e := url.Parse(strings.TrimSpace(string(b)))
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.RawQuery != "" || u.Path != "/" || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(u.Fragment) {
		return uiConfig{}, false
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1024 || port > 65535 {
		return uiConfig{}, false
	}
	return uiConfig{Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), Token: u.Fragment, CacheDir: dir}, true
}
