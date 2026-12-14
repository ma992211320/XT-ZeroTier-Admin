//go:build windows

package printsvc

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"pinming-projects/internal/rprint"
	"pinming-projects/internal/update"
)

// AttachParentConsole 把输出接回调用方的命令行窗口（exe 是 windowsgui 子系统）。
func AttachParentConsole() {
	const attachParentProcess = ^uintptr(0)
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := proc.Call(attachParentProcess); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
		log.SetOutput(f)
	}
}

// IsWindowsService 当前进程是不是被服务管理器拉起来的。
func IsWindowsService() bool {
	in, err := svc.IsWindowsService()
	return err == nil && in
}

type service struct {
	spec  Spec
	extra func(rt *rprint.Runtime, stop <-chan struct{})
}

func (s service) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending}
	rt := NewRuntime(Hostname(), s.spec.Version)
	rt.Start()
	status <- svc.Status{State: svc.Running, Accepts: accepted}
	log.Printf("服务启动 v%s", s.spec.Version)
	stop := make(chan struct{})
	go autoUpdateLoop(s.spec, rt, stop)
	if s.extra != nil {
		go s.extra(rt, stop)
	}
	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			status <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending}
			close(stop)
			rt.Stop()
			return false, 0
		}
	}
	return false, 0
}

// Run 以服务身份运行。extra 在服务里额外跑的东西（Win7 版的网页设置界面），可为 nil。
func Run(spec Spec, extra func(rt *rprint.Runtime, stop <-chan struct{})) error {
	setupLog()
	update.SetLogger(func(msg string) { log.Println(msg) })
	return svc.Run(spec.Name, service{spec: spec, extra: extra})
}

// setupLog 服务日志写到 %ProgramData%\XTRemotePrint\service.log，超过 5 MB 换新。
func setupLog() {
	dir := rprint.DataDir()
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "service.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 5<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
}

// Install 注册为开机自启服务并启动。已存在时只更新路径并启动。
func Install(spec Spec) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败（需要管理员权限）: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(spec.Name)
	if err == nil {
		if cfg, cerr := s.Config(); cerr == nil {
			cfg.BinaryPathName = `"` + exe + `" -service`
			_ = s.UpdateConfig(cfg)
		}
	} else {
		s, err = m.CreateService(spec.Name, exe, mgr.Config{
			DisplayName:      spec.Display,
			Description:      spec.Desc,
			StartType:        mgr.StartAutomatic,
			ServiceStartName: "LocalSystem",
		}, "-service")
		if err != nil {
			return fmt.Errorf("创建服务失败: %w", err)
		}
		_ = s.SetRecoveryActions([]mgr.RecoveryAction{
			{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
			{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
			{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
		}, 86400)
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State == svc.Running {
		return nil
	}
	return s.Start()
}

// Uninstall 停掉并删除服务。
func Uninstall(spec Spec) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(spec.Name)
	if err != nil {
		return fmt.Errorf("服务未安装")
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State != svc.Stopped {
		if _, err := s.Control(svc.Stop); err == nil {
			for i := 0; i < 30; i++ {
				time.Sleep(300 * time.Millisecond)
				if st, err := s.Query(); err == nil && st.State == svc.Stopped {
					break
				}
			}
		}
	}
	return s.Delete()
}

// State 服务状态：运行中 / 已停止 / 未安装 / 其他英文状态。
func State(spec Spec) string {
	m, err := mgr.Connect()
	if err != nil {
		return "未知"
	}
	defer m.Disconnect()
	s, err := m.OpenService(spec.Name)
	if err != nil {
		return "未安装"
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return "未知"
	}
	switch st.State {
	case svc.Running:
		return "运行中"
	case svc.Stopped:
		return "已停止"
	case svc.StartPending:
		return "正在启动"
	case svc.StopPending:
		return "正在停止"
	}
	return "未知"
}

func control(spec Spec, cmd svc.Cmd) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(spec.Name)
	if err != nil {
		return fmt.Errorf("服务未安装")
	}
	defer s.Close()
	if cmd == 0 {
		return s.Start()
	}
	_, err = s.Control(cmd)
	return err
}

// Start 启动服务。
func Start(spec Spec) error { return control(spec, 0) }

// StopWait 停服务并等句柄释放（绿色版自替换前必须先停）。
func StopWait(spec Spec) error {
	if State(spec) != "运行中" {
		return nil
	}
	if err := control(spec, svc.Stop); err != nil {
		return err
	}
	for i := 0; i < 30; i++ {
		time.Sleep(200 * time.Millisecond)
		if State(spec) != "运行中" {
			time.Sleep(1500 * time.Millisecond)
			return nil
		}
	}
	return fmt.Errorf("服务停止超时")
}
