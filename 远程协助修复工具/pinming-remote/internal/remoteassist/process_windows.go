//go:build windows

package remoteassist

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Start hands the actual session to the native application. It does not claim
// the peer is connected, authenticated or using a direct transport.
func Start(dir string, args ...string) error {
	exe, err := launchExe(dir)
	if err != nil {
		return err
	}
	c := exec.Command(exe, args...)
	c.Dir = filepath.Dir(exe)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func DeviceID(dir string) (string, error) {
	exe, err := launchExe(dir)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, "--get-id")
	c.Dir = filepath.Dir(exe)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := c.Output()
	if err != nil {
		return "", errors.New("暂时无法读取设备码，请先打开远程协助窗口")
	}
	return ParseDeviceIDOutput(string(b))
}

func programFiles() string {
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		return pf
	}
	return `C:\Program Files`
}

func officialDir() string { return filepath.Join(programFiles(), "RustDesk") }

// installedDir/installedExe are where RustDesk's own installer puts the
// Pinming build: the folder and exe are named after APP_NAME. Its service runs
// installedExe, so a copy without it (CS3.2.0/3.2.1 installed rustdesk.exe)
// never comes online.
func installedDir() string { return filepath.Join(programFiles(), AppName) }
func installedExe() string { return filepath.Join(installedDir(), AppName+".exe") }

func serviceExists(name string) bool {
	m, err := mgr.Connect()
	if err != nil {
		return false
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return false
	}
	s.Close()
	return true
}

// ServiceInstalled reports whether a PinmingRemote service is registered.
func ServiceInstalled() bool { return serviceExists(AppName) }

// ServiceReady reports whether the boot-time service is registered and the
// installed copy is byte-identical to the verified component, i.e. the device
// is online without the remote window open.
func ServiceReady(dir string) bool {
	if Verify(dir) != nil || !ServiceInstalled() {
		return false
	}
	return installedMatches(dir)
}

func installedMatches(dir string) bool {
	same, _ := sameFile(installedExe(), ExePath(dir))
	if !same {
		return false
	}
	same, _ = sameFile(filepath.Join(installedDir(), "librustdesk.dll"), filepath.Join(Home(dir), "librustdesk.dll"))
	return same
}

// launchExe prefers the installed copy when it is byte-identical to the
// verified component, so the UI talks to the service of the same build.
func launchExe(dir string) (string, error) {
	if err := Verify(dir); err != nil {
		return "", err
	}
	if installedMatches(dir) {
		return installedExe(), nil
	}
	return ExePath(dir), nil
}

// RustDesk keeps its settings under its own uninstall key. share_rdp unset
// means "also offer Windows Remote Desktop sessions": with an RDP session open
// the viewer asks which desktop to show, and picking the console one pulls the
// session back from RDP. The operator chose console-only (2026-10-23).
const installKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\` + AppName

// ConsoleOnly reports whether the service only serves the physical console.
func ConsoleOnly() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, installKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("share_rdp")
	return err == nil && v == "false"
}

// SetConsoleOnly runs elevated, after installation (reinstalling deletes the key).
func SetConsoleOnly() error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, installKey, registry.SET_VALUE)
	if err != nil {
		return errors.New("设置只连本机桌面失败：" + err.Error())
	}
	defer k.Close()
	return k.SetStringValue("share_rdp", "false")
}

// startService starts the service if it is registered but stopped.
func startService() {
	m, err := mgr.Connect()
	if err != nil {
		return
	}
	defer m.Disconnect()
	s, err := m.OpenService(AppName)
	if err != nil {
		return
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State == svc.Stopped {
		s.Start()
	}
}

func sameFile(a, b string) (bool, error) {
	ha, err := fileSHA(a)
	if err != nil {
		return false, err
	}
	hb, err := fileSHA(b)
	return err == nil && ha == hb, err
}

// InstallService runs elevated: RustDesk's own silent install copies the
// verified component to Program Files\PinmingRemote and registers the
// PinmingRemote service (start=auto).
func InstallService(dir string) error {
	if err := Verify(dir); err != nil {
		return err
	}
	if ServiceReady(dir) {
		startService()
		return nil
	}
	// A portable instance started earlier holds the same IPC pipe as the
	// service will; end it so the service's session process can take over.
	stopUnder(Home(dir))
	// A copy installed by CS3.2.0/3.2.1 has rustdesk.exe and a service pointing
	// at a missing PinmingRemote.exe; its own uninstaller clears both first.
	if old := filepath.Join(installedDir(), ZipExe); fileExists(old) && !fileExists(installedExe()) {
		runHidden(2*time.Minute, old, "--uninstall")
	}
	if err := runHidden(5*time.Minute, ExePath(dir), "--silent-install"); err != nil {
		return fmt.Errorf("远程组件安装程序执行失败：%w", err)
	}
	for i := 0; i < 30; i++ {
		if ServiceReady(dir) {
			startService()
			return nil
		}
		time.Sleep(time.Second)
	}
	if !fileExists(installedExe()) {
		return errors.New("安装程序已退出，但安装目录缺少远程组件主程序")
	}
	if _, _, err := ManagedServiceState(); err != nil {
		return err
	}
	return errors.New("远程组件安装文件校验未通过，请重新启用后台协助")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// OfficialInstalled reports an installed official RustDesk (folder or service).
func OfficialInstalled() bool {
	if fileExists(filepath.Join(officialDir(), ZipExe)) {
		return true
	}
	return serviceExists("RustDesk")
}

// CleanupUser ends every RustDesk process that is not the Pinming build and
// removes this user's official RustDesk traces and older component files.
// It does not need administrator rights.
func CleanupUser(dir string) {
	stopForeign(dir)
	for _, p := range LegacyFiles(dir) {
		os.Remove(p)
	}
	for _, p := range userLeftovers(os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")) {
		os.RemoveAll(p)
	}
}

// FinishCleanup records that the official RustDesk is gone.
func FinishCleanup(dir string) error { return markCleaned(dir) }

// stopForeign kills RustDesk processes outside our component folder: the
// official portable (packer and unpacked rustdesk.exe) and installed copies.
func stopForeign(dir string) {
	home := strings.ReplaceAll(Home(dir), "'", "''")
	inst := strings.ReplaceAll(installedDir(), "'", "''")
	ps := `$h='` + home + `'; $i='` + inst + `'; Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Name -like 'rustdesk*' -and -not ($_.Path -and ($_.Path.StartsWith($h, [StringComparison]::OrdinalIgnoreCase) -or $_.Path.StartsWith($i, [StringComparison]::OrdinalIgnoreCase))) } | Stop-Process -Force -ErrorAction SilentlyContinue`
	runHidden(30*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	time.Sleep(800 * time.Millisecond)
}

func stopUnder(dir string) {
	d := strings.ReplaceAll(dir, "'", "''")
	runHidden(30*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		`Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith('`+d+`', [StringComparison]::OrdinalIgnoreCase) } | Stop-Process -Force -ErrorAction SilentlyContinue`)
	time.Sleep(800 * time.Millisecond)
}

func runHidden(timeout time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c.Run()
}

// UninstallOfficial runs elevated: stop and remove the RustDesk service, run
// the official uninstaller, then delete what it leaves behind.
func UninstallOfficial() error {
	runHidden(30*time.Second, "sc.exe", "stop", "RustDesk")
	exe := filepath.Join(officialDir(), ZipExe)
	if _, err := os.Stat(exe); err == nil {
		runHidden(90*time.Second, exe, "--uninstall")
	}
	runHidden(30*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		`Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Name -like 'rustdesk*' -and $_.Path -and $_.Path.StartsWith('`+strings.ReplaceAll(officialDir(), "'", "''")+`', [StringComparison]::OrdinalIgnoreCase) } | Stop-Process -Force -ErrorAction SilentlyContinue`)
	runHidden(30*time.Second, "sc.exe", "delete", "RustDesk")
	runHidden(30*time.Second, "reg.exe", "delete", `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RustDesk`, "/f")
	time.Sleep(time.Second)
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	os.RemoveAll(filepath.Join(sysRoot, `ServiceProfiles\LocalService\AppData\Roaming\RustDesk`))
	if err := os.RemoveAll(officialDir()); err != nil {
		return errors.New("官方 RustDesk 文件仍被占用，请重启电脑后再打开远程协助")
	}
	if OfficialInstalled() {
		return errors.New("官方 RustDesk 后台服务未能删除，请重启电脑后再试")
	}
	return nil
}
