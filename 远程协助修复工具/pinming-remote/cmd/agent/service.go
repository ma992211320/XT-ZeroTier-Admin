package main

// Windows 服务：安装包执行 -install 注册为自动启动服务（延迟启动、崩溃自动重启），
// 锁主机重启或有人关窗口都不再掉线。服务模式没有控制台，输出写到
// %ProgramData%\PinmingLockAgent\agent.log。

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName    = "PinmingLockAgent"
	serviceDisplay = "品茗锁主机只读 Agent"
	serviceDesc    = "只读提供品茗网络锁授权与在线信息（端口 7810，仅本机与 ZeroTier 网段可访问），不修改品茗配置。"
)

type agentService struct{}

func (agentService) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	srv, err := startServer()
	if err != nil {
		fmt.Println(err)
		return true, 1
	}
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	if *autoUpdate {
		go autoUpdateLoop()
	} else {
		fmt.Println("自动更新: 已关闭（-autoupdate=false）")
	}
	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			st <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			st <- svc.Status{State: svc.StopPending}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = srv.Shutdown(ctx)
			cancel()
			fmt.Println("服务已停止。")
			return false, 0
		}
	}
	return false, 0
}

// redirectToLogFile 服务模式下把 fmt 输出改写到日志文件；超过 2MB 轮转一份。
func redirectToLogFile() {
	dir := filepath.Join(os.Getenv("ProgramData"), serviceName)
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "agent.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 2<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	os.Stdout = f
	os.Stderr = f
	fmt.Printf("\n===== %s 服务启动 Agent %s =====\n", time.Now().Format("2006-01-02 15:04:05"), agentVer)
}

func logFilePath() string {
	return filepath.Join(os.Getenv("ProgramData"), serviceName, "agent.log")
}

// serviceArgs 把命令行上显式给过的运行参数原样带进服务启动命令。
func serviceArgs() []string {
	skip := map[string]bool{"install": true, "uninstall": true, "testlog": true, "checkupdate": true}
	var args []string
	flag.Visit(func(f *flag.Flag) {
		if !skip[f.Name] {
			args = append(args, "-"+f.Name+"="+f.Value.String())
		}
	})
	return args
}

func installService() error {
	if !isElevated() {
		return fmt.Errorf("注册服务需要管理员权限：请右键「以管理员身份运行」，或用安装包安装")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败: %v", err)
	}
	defer m.Disconnect()

	// 已装过（升级/改参数）：先停掉删掉再重建。安装包升级时不带参数，
	// 这时沿用旧服务的参数（-port/-allow 等），不能被升级冲掉。
	args := serviceArgs()
	keepArgs := ""
	if old, err := m.OpenService(serviceName); err == nil {
		if len(args) == 0 {
			if cfg, err := old.Config(); err == nil {
				keepArgs = argsAfterExe(cfg.BinaryPathName)
			}
		}
		stopService(old)
		_ = old.Delete()
		old.Close()
		waitServiceGone(m)
	}

	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName:      serviceDisplay,
		Description:      serviceDesc,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}, args...)
	if err != nil {
		return fmt.Errorf("创建服务失败: %v", err)
	}
	defer s.Close()
	if keepArgs != "" {
		if cfg, err := s.Config(); err == nil {
			cfg.BinaryPathName = cfg.BinaryPathName + " " + keepArgs
			if err := s.UpdateConfig(cfg); err != nil {
				fmt.Println("沿用旧服务参数失败，已按默认参数注册:", err)
			} else {
				fmt.Println("沿用旧服务参数:", keepArgs)
			}
		}
	}
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
	}, 24*3600)
	if err := s.Start(); err != nil {
		return fmt.Errorf("服务已注册但启动失败: %v（日志 %s）", err, logFilePath())
	}
	fmt.Printf("已注册并启动服务「%s」，开机自动运行。日志: %s\n", serviceDisplay, logFilePath())
	return nil
}

var rxPortArg = regexp.MustCompile(`-port[= ]+(\d+)`)

// argsAfterExe 取服务命令行里 exe 之后的参数部分（exe 路径可能带引号和空格）。
func argsAfterExe(bin string) string {
	bin = strings.TrimSpace(bin)
	if strings.HasPrefix(bin, `"`) {
		if end := strings.Index(bin[1:], `"`); end >= 0 {
			return strings.TrimSpace(bin[end+2:])
		}
		return ""
	}
	if i := strings.Index(strings.ToLower(bin), ".exe"); i >= 0 {
		return strings.TrimSpace(bin[i+4:])
	}
	return ""
}

func uninstallService() error {
	if !isElevated() {
		return fmt.Errorf("卸载服务需要管理员权限")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	p := 7810
	s, err := m.OpenService(serviceName)
	if err == nil {
		// 防火墙规则名带端口：按服务登记的 -port 删，改过端口也删得干净
		if cfg, err := s.Config(); err == nil {
			if mm := rxPortArg.FindStringSubmatch(cfg.BinaryPathName); mm != nil {
				p, _ = strconv.Atoi(mm[1])
			}
		}
		stopService(s)
		_ = s.Delete()
		s.Close()
	}
	removeFirewall(p)
	if p != 7810 {
		removeFirewall(7810)
	}
	fmt.Println("已停止并删除服务，清理防火墙规则。")
	return nil
}

func stopService(s *mgr.Service) {
	st, err := s.Control(svc.Stop)
	if err != nil {
		return
	}
	for i := 0; i < 20 && st.State != svc.Stopped; i++ {
		time.Sleep(500 * time.Millisecond)
		if st, err = s.Query(); err != nil {
			return
		}
	}
}

func waitServiceGone(m *mgr.Mgr) {
	for i := 0; i < 20; i++ {
		s, err := m.OpenService(serviceName)
		if err != nil {
			return
		}
		s.Close()
		time.Sleep(250 * time.Millisecond)
	}
}

// serviceRunning 双击快捷方式时判断后台服务是否已在跑。
func serviceRunning() bool {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(m)
	name, _ := windows.UTF16PtrFromString(serviceName)
	h, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(h)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return false
	}
	return st.CurrentState == windows.SERVICE_RUNNING
}

// showServiceStatus 服务已在后台运行时，双击给一个看得懂的状态页而不是报端口占用。
func showServiceStatus() {
	fmt.Printf("品茗锁主机 Agent 已作为后台服务运行（开机自动启动，关掉本窗口不影响）。\n\n")
	c := http.Client{Timeout: 3 * time.Second}
	if resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/health", *port)); err == nil {
		resp.Body.Close()
		fmt.Printf("  本机自检: 127.0.0.1:%d 响应正常\n", *port)
	} else {
		fmt.Printf("  本机自检: 127.0.0.1:%d 无响应（%v）\n", *port, err)
	}
	if al, err := parseAllow(*allowFlag); err == nil {
		fmt.Printf("  允许访问: %s\n", al.describe())
	}
	fmt.Printf("  运行日志: %s\n\n", logFilePath())
	fmt.Println("如需停止：服务管理器里停止「" + serviceDisplay + "」，或运行 PinmingLockAgent.exe -uninstall（管理员）。")
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}
