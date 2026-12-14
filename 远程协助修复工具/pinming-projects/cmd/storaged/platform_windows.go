//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"pinming-projects/internal/update"
	"pinming-projects/internal/winsys"
)

// 服务名。安装脚本、卸载脚本、设置界面都按这个名字操作。
const (
	serviceName = "PinmingProjectsStorage"
	serviceDesc = "XT项目管理 储存端服务：为 ZeroTier 网络成员提供项目文件存取"
)

// attachParentConsole 把输出接回调用方的命令行窗口。
// exe 是 windowsgui 子系统（双击时不弹黑框），代价是默认没有控制台，
// fmt.Println 全部丢进虚空——带 -console/-install 排障时会一行都看不到。
func attachParentConsole() {
	const attachParentProcess = ^uintptr(0) // (DWORD)-1
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := proc.Call(attachParentProcess); r == 0 {
		return // 没有父控制台（比如从安装程序静默拉起），保持安静即可
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
		log.SetOutput(f)
	}
}

// ---------------------------------------------------------------------------
// Windows 服务
// ---------------------------------------------------------------------------

type storageService struct{ rt *Runtime }

// Execute 是 Windows 服务的主循环。
func (s *storageService) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending, CheckPoint: 1, WaitHint: 30000}
	// 冷启动读库、修复和失败上报可能较慢，持续向 SCM 报进度，
	// 防止它在自动恢复完成前误判超时。
	progressStop, progressDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(progressDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		checkpoint := uint32(1)
		for {
			select {
			case <-progressStop:
				return
			case <-ticker.C:
				checkpoint++
				select {
				case status <- svc.Status{State: svc.StartPending, CheckPoint: checkpoint, WaitHint: 30000}:
				case <-progressStop:
					return
				}
			}
		}
	}()
	defer func() {
		select {
		case <-progressStop:
		default:
			close(progressStop)
		}
		<-progressDone
	}()
	configureServiceRecovery()

	bs, err := loadBootstrap()
	if err != nil {
		log.Println("读引导配置失败:", err)
		reportStartupStatus(nil, "failed", "bootstrap", err.Error())
		return true, 1
	}
	rt, err := NewRuntime(bs)
	if err != nil {
		log.Println("初始化失败:", err)
		reportStartupStatus(bs, "failed", "database", err.Error())
		return true, 2
	}
	rt.startupReportsEnabled = true
	if err := rt.Start(); err != nil {
		log.Println("启动失败:", err)
		_ = rt.st.Close()
		reportStartupStatus(bs, "failed", startupStage(err, "listen"), err.Error())
		return true, 3
	}
	s.rt = rt
	close(progressStop)
	<-progressDone
	status <- svc.Status{State: svc.Running, Accepts: accepted}
	state, reason := "running", "服务已正常启动"
	if len(rt.startupRepairs) > 0 {
		state, reason = "recovered", "已自动修复数据库文件空权限并启动服务: "+strings.Join(rt.startupRepairs, "、")
	}
	go reportStartupStatus(bs, state, "listen", reason)
	go maybeReopenUIAfterUpdate()
	go rt.autoUpdateLoop()

	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			status <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending}
			rt.Stop()
			return false, 0
		}
	}
	return false, 0
}

// 更新绿色版后旧服务登记仍存在，也要补齐恢复策略。初始化主动返回
// 错误码时 SCM 同样重启，断网、磁盘稍晚就绪后不需要人去点击重试。
func configureServiceRecovery() {
	m, err := mgr.Connect()
	if err != nil {
		log.Printf("配置服务自动恢复失败: %v", err)
		return
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		log.Printf("读取服务自动恢复配置失败: %v", err)
		return
	}
	defer s.Close()
	if err := setServiceRecovery(s); err != nil {
		log.Printf("配置服务自动恢复失败: %v", err)
	}
}

func setServiceRecovery(s *mgr.Service) error {
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 86400); err != nil {
		return err
	}
	return s.SetRecoveryActionsOnNonCrashFailures(true)
}

// runService 以 Windows 服务身份运行。
func runService() error {
	setupServiceLog()
	update.SetLogger(func(msg string) { log.Println(msg) })
	return svc.Run(serviceName, &storageService{})
}

// setupServiceLog 服务模式下没有控制台，日志写到项目库旁边的文件。
func setupServiceLog() {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = `C:\ProgramData`
	}
	path := dir + `\PinmingProjects\storaged.log`
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
}

// installService 注册为开机自启的 Windows 服务。
func installService() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败（需要管理员权限）: %w", err)
	}
	defer m.Disconnect()

	if s, err := m.OpenService(serviceName); err == nil {
		s.Close()
		return fmt.Errorf("服务已存在，如需重装请先执行 -uninstall")
	}
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName: "XT项目管理储存端",
		Description: serviceDesc,
		StartType:   mgr.StartAutomatic,
		// 以 SYSTEM 运行：只有高于登录用户的身份，才能让 _系统 目录的
		// ACL 隔离真正生效（用户态勒索进程改不动版本库）
		ServiceStartName: "LocalSystem",
	}, "-service")
	if err != nil {
		return fmt.Errorf("创建服务失败: %w", err)
	}
	defer s.Close()

	// 崩溃后自动重启，避免半夜挂掉没人管
	if err := setServiceRecovery(s); err != nil {
		return fmt.Errorf("配置服务自动恢复失败: %w", err)
	}
	return startManagedService(s)
}

// uninstallService 停掉并删除服务，同时清理防火墙规则。
func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("服务未安装")
	}
	defer s.Close()

	if st, err := s.Query(); err == nil && st.State != svc.Stopped {
		if _, err := s.Control(svc.Stop); err == nil {
			for i := 0; i < 20; i++ {
				time.Sleep(300 * time.Millisecond)
				if st, err := s.Query(); err == nil && st.State == svc.Stopped {
					break
				}
			}
		}
	}
	_ = winsys.RemoveFirewallRule(fwRuleAPI)
	_ = winsys.RemoveFirewallRule(fwRuleDiscovery)
	return s.Delete()
}

// serviceState 返回服务当前状态，供设置界面显示。
func serviceState() string {
	st, ok := winsys.ServiceStatus(serviceName)
	if !ok {
		return "未安装"
	}
	switch st {
	case "Running":
		return "运行中"
	case "Stopped":
		return "已停止"
	}
	return st
}

// startService 启动已安装的服务。
func startService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("服务未安装")
	}
	defer s.Close()
	return startManagedService(s)
}

func startManagedService(s *mgr.Service) error {
	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State == svc.Running {
		return nil
	}
	if st.State == svc.StopPending {
		if err := waitManagedService(s, svc.Stopped); err != nil {
			return err
		}
	}
	if st.State != svc.StartPending {
		if err := s.Start(); err != nil {
			return fmt.Errorf("请求启动服务失败: %w", err)
		}
	}
	return waitManagedService(s, svc.Running)
}

func waitManagedService(s *mgr.Service, want svc.State) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		if want == svc.Running && st.State == svc.Stopped {
			return fmt.Errorf("服务启动后退出（Windows 错误 %d，服务错误 %d），请查看 %s", st.Win32ExitCode, st.ServiceSpecificExitCode, filepath.Join(filepath.Dir(bootstrapPath()), "storaged.log"))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待服务状态 %d 超时（当前 %d）", want, st.State)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// stopService 停止服务。
func stopService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("服务未安装")
	}
	defer s.Close()
	_, err = s.Control(svc.Stop)
	return err
}

// stopServiceWait 服务未在跑则直接返回；否则停掉并等到句柄释放。
// 绿色版自替换前必须先停服务，否则 exe 被锁。
func stopServiceWait() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		if err == windows.ERROR_SERVICE_DOES_NOT_EXIST {
			return nil
		}
		return err
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil || st.State == svc.Stopped {
		return err
	}
	if st.State != svc.StopPending {
		if _, err := s.Control(svc.Stop); err != nil {
			return err
		}
	}
	return waitManagedService(s, svc.Stopped)
}

// isWindowsService 当前进程是不是被服务管理器拉起来的。
func isWindowsService() bool {
	inService, err := svc.IsWindowsService()
	return err == nil && inService
}

// maybeReopenUIAfterUpdate 绿色版刚换包时由新服务在用户会话再开一次设置界面。
func maybeReopenUIAfterUpdate() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if !update.ShouldReopenUI(exe) {
		return
	}
	time.Sleep(2 * time.Second)
	update.WaitForPredecessor(0, update.MutexStorage)
	if !update.ShouldReopenUI(exe) {
		return
	}
	if err := launchUIInUserSession(exe); err != nil {
		log.Println("更新后打开设置界面失败:", err)
		return
	}
	update.ClearReopenMark(exe)
	log.Println("更新后已在用户会话打开设置界面")
}

func launchUIInUserSession(exe string) error {
	sid := windows.WTSGetActiveConsoleSessionId()
	if sid == 0xFFFFFFFF {
		return fmt.Errorf("没有活动登录会话")
	}
	var token windows.Token
	if err := windows.WTSQueryUserToken(sid, &token); err != nil {
		return fmt.Errorf("取用户令牌失败: %w", err)
	}
	defer token.Close()

	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, token, false); err != nil {
		return fmt.Errorf("创建用户环境失败: %w", err)
	}
	defer windows.DestroyEnvironmentBlock(env)

	exe16, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	dir16, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	desktop, err := windows.UTF16PtrFromString(`winsta0\default`)
	if err != nil {
		return err
	}
	cmdLine, err := windows.UTF16PtrFromString(`"` + exe + `"`)
	if err != nil {
		return err
	}

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = desktop
	si.Flags = windows.STARTF_USESHOWWINDOW
	si.ShowWindow = windows.SW_SHOWNORMAL

	var pi windows.ProcessInformation
	err = windows.CreateProcessAsUser(
		token, exe16, cmdLine,
		nil, nil, false,
		windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_NEW_CONSOLE,
		env, dir16, &si, &pi,
	)
	if err != nil {
		return err
	}
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)
	return nil
}
