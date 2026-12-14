// XTMeshHelper Mac: an ordinary-user local UI and a root LaunchDaemon with a
// fixed, per-user Unix socket API. No shell commands are accepted by the daemon.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

//go:embed web/* assets/*
var resources embed.FS

var AppVersion = "0.1.3"

const defaultHome = "/Library/Application Support/XTMeshMac"

var home = defaultHome

const label = "com.xt.meshmac"
const plist = "/Library/LaunchDaemons/com.xt.meshmac.plist"
const panel = "https://zero.kj1001.top"

func main() {
	daemon := flag.Bool("daemon", false, "run the installed background service")
	install := flag.Bool("install-helper", false, "install the administrator service")
	uninstall := flag.Bool("uninstall", false, "restore networking and remove this helper")
	uid := flag.Int("uid", -1, "owner of the local control socket")
	version := flag.Bool("version", false, "print version")
	restartUI := flag.Bool("restart-ui", false, "resume an updated local UI using inherited descriptors")
	bootstrap := flag.Bool("bootstrap-update", false, "install this release and reopen the local UI")
	flag.Parse()
	if *version {
		fmt.Printf("XTMeshHelper Mac %s %s/%s\n", AppVersion, runtime.GOOS, runtime.GOARCH)
		return
	}
	if runtime.GOOS != "darwin" {
		log.Fatal("本程序仅用于 macOS")
	}
	var err error
	switch {
	case *restartUI:
		err = resumeUI()
	case *bootstrap:
		err = bootstrapUpdate()
	case *install:
		err = installHelper(*uid)
	case *uninstall:
		err = uninstallHelper()
	case *daemon:
		err = runDaemon(*uid)
	default:
		err = runUI()
	}
	if err != nil {
		log.Print(err)
		if !*daemon && !*install && !*uninstall {
			dialog(err.Error())
		}
		os.Exit(1)
	}
}

func socketPath() string { return filepath.Join(home, "control.sock") }

var command = systemCommand

func systemCommand(timeout time.Duration, path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	b, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(b))
		if detail == "" {
			detail = err.Error()
		}
		return string(b), fmt.Errorf("%s 执行失败：%s", filepath.Base(path), detail)
	}
	return strings.TrimSpace(string(b)), nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".xtmesh-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

func readJSON(path string, v any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}

func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", `\r`, "\n", `\n`).Replace(s) + `"`
}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func dialog(s string) {
	_, _ = command(60*time.Second, "/usr/bin/osascript", "-e", "display dialog "+appleString(s)+" with title \"XT组网助手 Mac\" buttons {\"好\"} default button 1")
}

func helperClient() *http.Client {
	return &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socketPath())
	}}}
}

const maxHelperReply = 8 << 20

func helperCall(method, path string, body io.Reader) ([]byte, error) {
	r, e := http.NewRequest(method, "http://localhost"+path, body)
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/json")
	hc := helperClient()
	defer hc.Transport.(*http.Transport).CloseIdleConnections()
	res, e := hc.Do(r)
	if e != nil {
		return nil, errors.New("后台服务未启动，请点击「安装后台服务」并允许管理员权限")
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, maxHelperReply+1))
	if e != nil {
		return nil, e
	}
	if len(b) > maxHelperReply {
		// 截断的 JSON 会让页面报解析错误并隐藏全部功能，明确报错优于静默截断。
		return nil, errors.New("后台返回的数据过大，请重启后台服务")
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s", strings.TrimSpace(string(b)))
	}
	return b, nil
}

func installHelper(uid int) error {
	if os.Geteuid() != 0 || uid < 501 {
		return errors.New("请由应用请求管理员权限安装后台服务")
	}
	if _, e := os.Stat("/Users"); e != nil {
		return e
	}
	if e := os.MkdirAll(home, 0755); e != nil {
		return e
	}
	i, e := os.Lstat(home)
	if e != nil {
		return e
	}
	st, ok := i.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || i.Mode()&os.ModeSymlink != 0 || i.Mode().Perm()&0022 != 0 {
		return errors.New("后台目录必须归 root 所有，且其他用户不可写入")
	}
	unlock, e := acquireInstallLock()
	if e != nil {
		return e
	}
	defer unlock()
	var old struct {
		UID int `json:"uid"`
	}
	if readJSON(filepath.Join(home, "owner.json"), &old) == nil && old.UID != uid {
		return errors.New("后台已由另一个 Mac 用户安装，请先卸载旧后台")
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	b, e := os.ReadFile(exe)
	if e != nil {
		return e
	}
	// The UI executable may have been signed as part of an .app bundle. Its
	// copy must be signed as a standalone tool before the existing job stops.
	stage, e := os.MkdirTemp(home, ".install-")
	if e != nil {
		return e
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stage)
		}
	}()
	tmp := filepath.Join(stage, "XTMeshHelperMac")
	if e = os.WriteFile(tmp, b, 0755); e != nil {
		return e
	}
	e = installStagedHelper(tmp, uid, plist)
	if e != nil {
		if _, backupErr := os.Lstat(filepath.Join(stage, "previous-helper")); backupErr == nil {
			cleanupStage = false
			e = fmt.Errorf("%w；旧后台副本保留在 %s", e, stage)
		}
	}
	return e
}

func uninstallHelper() error {
	if os.Geteuid() != 0 {
		return errors.New("卸载后台需要管理员权限")
	}
	unlock, e := acquireInstallLock()
	if e != nil {
		return e
	}
	defer unlock()
	if _, e := helperCall("POST", "/shutdown", strings.NewReader("{}")); e != nil {
		// Recovery is independent of the website and the UI.
		if e = recoverNetwork(); e != nil {
			return e
		}
	}
	_, _ = command(20*time.Second, "/bin/launchctl", "bootout", "system/"+label)
	if e := recoverNetwork(); e != nil {
		return e
	}
	for _, p := range []string{plist, filepath.Join(home, "XTMeshHelperMac"), filepath.Join(home, "account.json"), socketPath()} {
		if e := os.Remove(p); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	fmt.Println("后台已卸载，已恢复 DNS；ZeroTier 和原有网络保留。日志保留在 " + home)
	return nil
}

func runDaemon(uid int) error {
	if os.Geteuid() != 0 || uid < 501 {
		return errors.New("后台必须由安装后的 LaunchDaemon 启动")
	}
	if e := recoverNetwork(); e != nil {
		return fmt.Errorf("恢复上次网络设置失败：%w", e)
	}
	if e := prepareAssets(); e != nil {
		return e
	}
	_ = os.Remove(socketPath())
	l, e := net.Listen("unix", socketPath())
	if e != nil {
		return e
	}
	defer l.Close()
	if e = os.Chown(socketPath(), uid, -1); e != nil {
		return e
	}
	if e = os.Chmod(socketPath(), 0600); e != nil {
		return e
	}
	d := newDaemon()
	defer d.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.loop(ctx)
	srv := &http.Server{Handler: d, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 50 * time.Second}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sig)
	go func() {
		select {
		case <-sig:
		case <-d.shutdown:
		}
		cancel()
		_ = srv.Close()
	}()
	e = srv.Serve(l)
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
