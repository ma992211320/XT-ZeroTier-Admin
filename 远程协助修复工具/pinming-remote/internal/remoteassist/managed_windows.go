//go:build windows

package remoteassist

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func managedService(access uint32) (*mgr.Mgr, *mgr.Service, error) {
	return openManagedService(access, AppName, installedExe())
}

func openManagedService(access uint32, serviceName, executable string) (*mgr.Mgr, *mgr.Service, error) {
	handle, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	m := &mgr.Mgr{Handle: handle}
	if err != nil {
		return nil, nil, err
	}
	name, _ := windows.UTF16PtrFromString(serviceName)
	handle, err = windows.OpenService(m.Handle, name, access)
	s := &mgr.Service{Name: serviceName, Handle: handle}
	if err != nil {
		m.Disconnect()
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil, nil, fmt.Errorf("远程后台服务未注册（Windows 1060），请启用后台协助：%w", err)
		}
		return nil, nil, fmt.Errorf("读取远程后台服务失败：%w", err)
	}
	c, err := s.Config()
	if err == nil {
		var args []string
		args, err = windows.DecomposeCommandLine(c.BinaryPathName)
		if err == nil && (len(args) != 2 || !strings.EqualFold(filepath.Clean(args[0]), filepath.Clean(executable)) || args[1] != "--service") {
			err = errors.New("远程后台服务路径异常，已取消操作")
		}
	}
	if err != nil {
		s.Close()
		m.Disconnect()
		return nil, nil, err
	}
	return m, s, nil
}
func ManagedServiceState() (bool, bool, error) {
	return namedServiceState(AppName, installedExe())
}

func XTServiceState(executable string) (bool, bool, error) {
	return namedServiceState("XTRemoteEngine", executable)
}

func namedServiceState(name, executable string) (bool, bool, error) {
	m, s, err := openManagedService(windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS, name, executable)
	if err != nil {
		return false, false, err
	}
	defer m.Disconnect()
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return false, false, err
	}
	c, err := s.Config()
	return st.State == svc.Running, c.StartType == mgr.StartAutomatic, err
}

// SetManagedBackground changes only the allowlisted PinmingRemote service.
// Disabling first prevents service restarts, then stops the server and its UI.
func SetManagedBackground(enabled bool) error {
	return setBackground(AppName, installedExe(), enabled)
}

func SetXTBackground(executable string, enabled bool) error {
	return setBackground("XTRemoteEngine", executable, enabled)
}

func setBackground(name, executable string, enabled bool) error {
	m, s, err := openManagedService(windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS|windows.SERVICE_CHANGE_CONFIG|windows.SERVICE_START|windows.SERVICE_STOP, name, executable)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	c, err := s.Config()
	if err != nil {
		return err
	}
	c.StartType = mgr.StartDisabled
	if enabled {
		c.StartType = mgr.StartAutomatic
	}
	if err = s.UpdateConfig(c); err != nil {
		return err
	}
	st, err := s.Query()
	if err != nil {
		return err
	}
	want := svc.Stopped
	if enabled {
		want = svc.Running
		if st.State == svc.Stopped {
			err = s.Start()
		}
	} else if st.State != svc.Stopped {
		_, err = s.Control(svc.Stop)
	}
	if err != nil {
		return err
	}
	deadline := time.Now().Add(25 * time.Second)
	for {
		st, err = s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("远程服务未完成状态切换，请刷新后重试")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !enabled {
		// Terminate only the installed engine's exact executable, not foreign RustDesk.
		exe := strings.ReplaceAll(executable, "'", "''")
		if err = runHidden(20*time.Second, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference='Stop'; Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -and [String]::Equals($_.Path,'`+exe+`',[StringComparison]::OrdinalIgnoreCase) } | Stop-Process -Force -ErrorAction Stop`); err != nil {
			return fmt.Errorf("服务已停止，但会话窗口尚未全部退出：%w", err)
		}
	}
	return nil
}

// Remove only known component shortcuts whose resolved target is our engine.
func RemoveManagedShortcuts() error {
	exe := strings.ReplaceAll(installedExe(), "'", "''")
	return runHidden(20*time.Second, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference='Stop'; $w=New-Object -ComObject WScript.Shell; $dirs=@([Environment]::GetFolderPath('Desktop'),[Environment]::GetFolderPath('CommonDesktopDirectory'),[Environment]::GetFolderPath('Programs'),[Environment]::GetFolderPath('CommonPrograms')); foreach($d in $dirs){ if(!$d){continue}; foreach($p in @((Join-Path $d 'PinmingRemote.lnk'),(Join-Path $d 'PinmingRemote\PinmingRemote.lnk'),(Join-Path $d 'PinmingRemote\Uninstall PinmingRemote.lnk'),(Join-Path $d 'Startup\PinmingRemote Tray.lnk'))){if(Test-Path -LiteralPath $p){$l=$w.CreateShortcut($p);if([String]::Equals($l.TargetPath,'`+exe+`',[StringComparison]::OrdinalIgnoreCase)){Remove-Item -LiteralPath $p -Force}}}}`)
}

// Copy first into an administrator-owned directory, then verify the pinned ZIP.
// No executable from the caller-controlled component cache runs elevated.
func InstallManagedPackage(archive string) error {
	stage, err := os.MkdirTemp(programFiles(), ".xtbox-remote-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	source, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer source.Close()
	target := filepath.Join(stage, ZipName)
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(source, maxZip+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxZip {
		return errors.New("组件包超过大小限制")
	}
	if err = Import(stage, target); err != nil {
		return err
	}
	return InstallService(stage)
}

// ManagedComponentMatches prevents a cache of one build from driving a service
// installed from another build. Upgrades require the explicit enable action.
func ManagedComponentMatches(dir string) bool { return Verify(dir) == nil && installedMatches(dir) }
