// XTBoxRelay runs independently of the Wails window under Windows SCM.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"pinming-remote/internal/relayjournal"
)

const serviceName = relayjournal.ServiceName

type relayService struct{ dir string }

func (s relayService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending, WaitHint: 30000}
	journal, err := relayjournal.Open(filepath.Join(s.dir, "journal"))
	if err != nil {
		return true, 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func() {
		if _, err := firewall(context.Background(), false); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	reportDone := make(chan struct{})
	go func() { defer close(reportDone); journal.Run(ctx, relayjournal.SendEvents) }()
	exited := make(chan error, 1)
	refresh := make(chan struct{}, 1)
	refreshFirewall := make(chan struct{}, 1)
	go func() { exited <- runRelayWithFirewall(ctx, journal, refresh, refreshFirewall) }()
	current := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	status <- current
	for {
		select {
		case err = <-exited:
			cancel()
			<-reportDone
			if err != nil {
				return true, 1
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- current
				select {
				case refresh <- struct{}{}:
				default:
				}
				select {
				case refreshFirewall <- struct{}{}:
				default:
				}
			case svc.Stop, svc.Shutdown:
				current = svc.Status{State: svc.StopPending, WaitHint: 15000}
				status <- current
				cancel()
				tick := time.NewTicker(2 * time.Second)
				defer tick.Stop()
				for {
					select {
					case <-exited:
						<-reportDone
						return false, 0
					case <-tick.C:
						current.CheckPoint++
						status <- current
					}
				}
			}
		}
	}
}

// Only basic SCM properties are needed to verify ownership and preserve the
// start type. Optional description and delayed-start queries can fail separately.
func serviceConfig(s *mgr.Service) (string, uint32, error) {
	var needed uint32
	err := windows.QueryServiceConfig(s.Handle, nil, 0, &needed)
	if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || needed < uint32(unsafe.Sizeof(windows.QUERY_SERVICE_CONFIG{})) || needed > 8192 {
		return "", 0, fmt.Errorf("QueryServiceConfigW size %d: %v", needed, err)
	}
	buf := make([]byte, needed)
	cfg := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buf[0]))
	if err := windows.QueryServiceConfig(s.Handle, cfg, uint32(len(buf)), &needed); err != nil {
		return "", 0, fmt.Errorf("QueryServiceConfigW: %w", err)
	}
	return windows.UTF16PtrToString(cfg.BinaryPathName), cfg.StartType, nil
}

func changeStartType(s *mgr.Service, kind uint32) error {
	if err := windows.ChangeServiceConfig(s.Handle, windows.SERVICE_NO_CHANGE, kind, windows.SERVICE_NO_CHANGE, nil, nil, nil, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("ChangeServiceConfigW: %w", err)
	}
	return nil
}

func await(s *mgr.Service, state svc.State) error {
	deadline := time.Now().Add(90 * time.Second)
	for {
		var status windows.SERVICE_STATUS
		if err := windows.QueryServiceStatus(s.Handle, &status); err != nil {
			return fmt.Errorf("QueryServiceStatus: %w", err)
		}
		if svc.State(status.CurrentState) == state {
			return nil
		}
		if state == svc.Running && svc.State(status.CurrentState) == svc.Stopped {
			return fmt.Errorf("service stopped during startup (Win32 %d, service %d)", status.Win32ExitCode, status.ServiceSpecificExitCode)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("service state timed out (current %d, expected %d)", status.CurrentState, state)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// The installer invokes only these fixed operations. An unrelated service with
// the same name must never be started/stopped or replaced.
func manage(command, exe string) (int, error) {
	m, err := mgr.Connect()
	if err != nil {
		return 1, fmt.Errorf("OpenSCManagerW: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	missing := errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
	if err != nil && !missing {
		return 1, fmt.Errorf("OpenServiceW: %w", err)
	}
	if missing {
		if command != "install" {
			if command == "prepare" {
				return 3, nil
			}
			if command == "remove" {
				return 0, nil
			}
			return 1, errors.New("中转服务尚未安装")
		}
		s, err = m.CreateService(serviceName, exe, mgr.Config{DisplayName: "XT盒子自动中转", StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal})
		if err != nil {
			return 1, fmt.Errorf("CreateServiceW: %w", err)
		}
	}
	defer s.Close()
	image, kind, err := serviceConfig(s)
	if err != nil {
		return 1, err
	}
	if !strings.EqualFold(image, exe) && !strings.EqualFold(image, "\""+exe+"\"") {
		return 1, errors.New("已有同名服务的路径不匹配")
	}
	switch command {
	case "install", "start", "enable":
		if command == "install" {
			restarts := []mgr.RecoveryAction{
				{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
				{Type: mgr.ServiceRestart, Delay: 2 * time.Minute},
				{Type: mgr.ServiceRestart, Delay: 10 * time.Minute},
			}
			if err = s.SetRecoveryActions(restarts, 86400); err != nil {
				fmt.Fprintf(os.Stderr, "SetRecoveryActions: %v\n", err)
			} else if err = s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
				fmt.Fprintf(os.Stderr, "SetRecoveryActionsOnNonCrashFailures: %v\n", err)
			}
		}
		if command == "enable" && kind != mgr.StartAutomatic {
			if err = changeStartType(s, mgr.StartAutomatic); err != nil {
				return 1, err
			}
			kind = mgr.StartAutomatic
		}
		if kind == mgr.StartDisabled {
			return 0, nil
		}
		if err = s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return 1, fmt.Errorf("StartServiceW: %w", err)
		}
		if err = await(s, svc.Running); err != nil {
			return 1, err
		}
	case "prepare", "remove", "disable":
		if command == "disable" && kind != mgr.StartDisabled {
			if err = changeStartType(s, mgr.StartDisabled); err != nil {
				return 1, err
			}
		}
		st, err := s.Query()
		if err != nil {
			return 1, err
		}
		alreadyStopped := st.State == svc.Stopped
		if !alreadyStopped {
			if st.State != svc.StopPending {
				if _, err = s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
					return 1, err
				}
			}
			if err = await(s, svc.Stopped); err != nil {
				return 1, err
			}
		}
		if command == "remove" || command == "disable" {
			_, cleanupErr := firewall(context.Background(), false)
			if cleanupErr != nil {
				fmt.Fprintln(os.Stderr, cleanupErr)
			}
			if command == "remove" {
				if err := s.Delete(); err != nil {
					return 1, fmt.Errorf("DeleteService: %w", err)
				}
			}
		}
		if command == "prepare" && alreadyStopped {
			return 2, nil
		}
	default:
		return 1, errors.New("未知服务管理操作")
	}
	return 0, nil
}

func run() (int, error) {
	dir, err := relayjournal.InstallDir()
	if err != nil {
		return 1, err
	}
	exe := filepath.Join(dir, "XTBoxRelay.exe")
	if len(os.Args) > 1 {
		if len(os.Args) != 2 {
			return 1, errors.New("无效管理参数")
		}
		return manage(os.Args[1], exe)
	}
	err = svc.Run(serviceName, relayService{dir})
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func main() {
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}
