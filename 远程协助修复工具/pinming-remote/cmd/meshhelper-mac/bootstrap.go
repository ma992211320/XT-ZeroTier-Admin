package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func bootstrapUpdate() error {
	if os.Geteuid() == 0 {
		return errors.New("请以当前 Mac 用户运行升级脚本，管理员权限由系统弹窗请求")
	}
	if b, e := helperCall("GET", "/state", nil); e == nil {
		var s macState
		if json.Unmarshal(b, &s) == nil {
			if cmp, e := compareRelease(s.Version, AppVersion); e == nil && cmp > 0 {
				return errors.New("后台版本比此安装包更新，已阻止降级")
			}
		}
	}
	app, e := currentApp()
	if e != nil {
		return e
	}
	apps, e := userAppsDir()
	if e != nil {
		return e
	}
	swap, e := prepareUserApp(app, apps, AppVersion)
	if e != nil {
		return e
	}
	fmt.Println("正在升级后台服务，请在 macOS 提示中授权。")
	if e = installHelperPrivileged(appExecutable(swap.target)); e != nil {
		if re := swap.rollback(); re != nil {
			return fmt.Errorf("%v；应用回滚失败：%w", e, re)
		}
		return e
	}
	swap.commit()
	if e = stopLegacyUI(); e != nil {
		return fmt.Errorf("后台和应用已更新；请在活动监视器退出当前用户的 XTMeshHelperMac 后，打开 %s：%w", swap.target, e)
	}
	_, e = command(10*time.Second, "/usr/bin/open", "-n", swap.target)
	return e
}

func stopLegacyUI() error {
	cache, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	dir := filepath.Join(cache, "XTMeshMac")
	b, e := os.ReadFile(filepath.Join(dir, "ui.url"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	u, e := url.Parse(strings.TrimSpace(string(b)))
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		return errors.New("旧管理页面地址无效")
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return errors.New("旧管理端口无效")
	}
	out, e := command(5*time.Second, "/usr/sbin/lsof", "-nP", "-t", "-a", "-u", strconv.Itoa(os.Getuid()), "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN")
	if e != nil && strings.TrimSpace(out) == "" {
		return nil
	}
	for _, s := range strings.Fields(out) {
		pid, e := strconv.Atoi(s)
		if e != nil || pid <= 1 || pid == os.Getpid() {
			return errors.New("旧界面进程号无效")
		}
		info, e := command(4*time.Second, "/bin/ps", "-p", s, "-o", "uid=,comm=")
		if e != nil {
			return e
		}
		if !ownedUIProcess(info, os.Getuid()) {
			return errors.New("端口未由当前用户的 XT组网助手界面占用，未停止其他程序")
		}
		if e = syscall.Kill(pid, syscall.SIGTERM); e != nil && e != syscall.ESRCH {
			return e
		}
	}
	for i := 0; i < 30; i++ {
		c, e := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 100*time.Millisecond)
		if e != nil {
			return nil
		}
		_ = c.Close()
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("旧界面仍在退出，请稍后重新打开应用")
}

func ownedUIProcess(info string, uid int) bool {
	f := strings.Fields(info)
	return uid != 0 && len(f) >= 2 && f[0] == strconv.Itoa(uid) && filepath.Base(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(info), f[0]))) == "XTMeshHelperMac"
}
