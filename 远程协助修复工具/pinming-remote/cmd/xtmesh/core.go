package main

// 分流内核（mihomo Linux 版，装在 /usr/local/lib/xtmesh/xtmesh-core）。由后台启动和看管：
// 配置变了就重启，退出了就拉起。内核是后台的子进程，systemd 停服务时会一起结束。

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"pinming-remote/internal/meshrule"
)

const (
	coreExeName    = "xtmesh-core"
	coreController = "127.0.0.1:19190"
)

func coreHome() string { return filepath.Join(varDir, "core") }
func coreExe() string  { return filepath.Join(coreDir, coreExeName) }

type coreRunner struct {
	cmd     *exec.Cmd
	exited  chan struct{}
	config  []byte
	secret  string
	ifRoute [2]string // 已加的出口网卡默认路由：网关、网卡
}

func (c *coreRunner) running() bool {
	if c.cmd == nil {
		return false
	}
	select {
	case <-c.exited:
		return false
	default:
		return true
	}
}

// ensure 按期望配置运行内核；配置没变且还在运行就只补路由。
func (c *coreRunner) ensure(o meshrule.Options, gateway, dev string) error {
	if c.secret == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		c.secret = hex.EncodeToString(b)
	}
	o.Controller, o.Secret = coreController, c.secret
	cfg, err := meshrule.Config(o)
	if err != nil {
		return err
	}
	if err := c.setIfaceRoute(gateway, dev); err != nil {
		return err
	}
	if c.running() && bytes.Equal(cfg, c.config) {
		return nil
	}
	if err := prepareCoreHome(); err != nil {
		return err
	}
	return c.start(cfg, coreHome(), coreController, "分流内核（"+o.Mode+"）")
}

// start 同时用于 TUN 内核和独立的本机兼容代理；工作目录和控制端口互不共用。
func (c *coreRunner) start(cfg []byte, home, controller, label string) error {
	if c.running() && bytes.Equal(cfg, c.config) {
		return nil
	}
	c.stopProcess()
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	cfgPath := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(cfgPath, cfg, 0600); err != nil {
		return err
	}
	logf, _ := os.OpenFile(filepath.Join(home, "core.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	cmd := exec.Command(coreExe(), "-d", home, "-f", cfgPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} // 后台意外退出时内核跟着退
	if logf != nil {
		cmd.Stdout, cmd.Stderr = logf, logf
	}
	if err := cmd.Start(); err != nil {
		if logf != nil {
			logf.Close()
		}
		return errors.New("启动" + label + "失败：" + err.Error())
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		if logf != nil {
			logf.Close()
		}
		close(exited)
	}()
	c.cmd, c.exited, c.config = cmd, exited, cfg
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		if !c.running() {
			return errors.New(label + "启动后马上退出了：" + coreLogAt(home))
		}
		if c.healthyAt(controller) {
			logLine(label + "已启动")
			return nil
		}
	}
	c.stopProcess()
	return errors.New(label + " 10 秒内没有就绪：" + coreLogAt(home))
}

func (c *coreRunner) healthy() bool {
	return c.healthyAt(coreController)
}

func (c *coreRunner) healthyAt(controller string) bool {
	req, _ := http.NewRequest("GET", "http://"+controller+"/version", nil)
	req.Header.Set("Authorization", "Bearer "+c.secret)
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr, Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

func (c *coreRunner) stop() {
	if c.running() {
		logLine("分流内核已停止")
	}
	c.stopProcess()
	_ = c.setIfaceRoute("", "")
}

func (c *coreRunner) stopProcess() {
	if c.running() {
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-c.exited:
		case <-time.After(5 * time.Second):
			_ = c.cmd.Process.Kill()
			<-c.exited
		}
	}
	c.cmd, c.config = nil, nil
}

// setIfaceRoute 出口所在的 ZeroTier 网卡上加一条高跃点默认路由，内核绑定该网卡出站时才有路可走。
// 每轮都 replace 一遍，被系统删掉会自己补回。gateway 为空表示撤掉。
func (c *coreRunner) setIfaceRoute(gateway, dev string) error {
	if c.ifRoute[0] != "" && (c.ifRoute[0] != gateway || c.ifRoute[1] != dev) {
		_, _ = ipCmd("route", "del", "default", "via", c.ifRoute[0], "dev", c.ifRoute[1], "metric", ifaceMetric)
		c.ifRoute = [2]string{}
	}
	if gateway == "" {
		return nil
	}
	if _, err := ipCmd("route", "replace", "default", "via", gateway, "dev", dev, "metric", ifaceMetric); err != nil {
		return errors.New("给出口网卡加路由失败：" + err.Error())
	}
	c.ifRoute = [2]string{gateway, dev}
	return nil
}

// stopStrayCore 结束上次留下的内核进程，撤掉它用的出口网卡路由。
func stopStrayCore() {
	_ = exec.Command("pkill", "-x", coreExeName).Run()
	out, _ := ipCmd("-4", "route", "show", "default")
	for _, d := range parseDefaultRoutes(out) {
		if d.Metric == 9000 && strings.HasPrefix(d.Dev, "zt") {
			_, _ = ipCmd("route", "del", "default", "via", d.GW, "dev", d.Dev, "metric", ifaceMetric)
		}
	}
}

// prepareCoreHome 把安装目录里的地理数据和规则复制到内核工作目录（内核之后每天从本站更新，不再覆盖规则）。
func prepareCoreHome() error {
	if _, err := os.Stat(coreExe()); err != nil {
		return errors.New("找不到分流内核，请重新安装 xtmesh")
	}
	if err := os.MkdirAll(filepath.Join(coreHome(), "ruleset"), 0700); err != nil {
		return err
	}
	for _, f := range []string{"Country.mmdb", "geosite.dat"} {
		dst := filepath.Join(coreHome(), f)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := copyFile(filepath.Join(coreDir, f), dst); err != nil {
			return errors.New("缺少分流数据 " + f + "，请重新安装 xtmesh")
		}
	}
	for _, rs := range meshrule.RuleSets {
		dst := filepath.Join(coreHome(), "ruleset", rs.Name+".yaml")
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		_ = copyFile(filepath.Join(coreDir, "ruleset", rs.Name+".txt"), dst)
	}
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0600)
}

func lastCoreLog() string {
	return coreLogAt(coreHome())
}

func coreLogAt(home string) string {
	b, _ := os.ReadFile(filepath.Join(home, "core.log"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if s := strings.TrimSpace(lines[len(lines)-1]); s != "" {
		if len(s) > 200 {
			s = s[:200]
		}
		return s
	}
	return "没有日志"
}
