//go:build windows

package rprint

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pinming-projects/internal/winsys"
)

func ps(timeout time.Duration, script string) (string, error) {
	out, err := winsys.RunPowerShell(timeout, "$ErrorActionPreference='Stop'; "+script)
	if err != nil {
		return out, fmt.Errorf("%s", firstLine(out, err))
	}
	return out, nil
}

func firstLine(out string, err error) string {
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return err.Error()
}

// DriverInstalled 本机是否已有这个驱动。
func DriverInstalled(driver string) bool {
	out, err := ps(30*time.Second, "if (Get-PrinterDriver -Name "+PSQuote(driver)+" -ErrorAction SilentlyContinue) { 'yes' }")
	return err == nil && strings.TrimSpace(out) == "yes"
}

// InstallDriver 装驱动：本机已有就跳过；共享端是系统自带驱动就按名字装；
// 否则把共享端的驱动包拷过来，pnputil 导入驱动库后再装。
func InstallDriver(addr string, port int, key, printer, driver string) error {
	if DriverInstalled(driver) {
		return nil
	}
	inf, err := DownloadDriver(addr, port, key, printer, filepath.Join(DataDir(), "drivers"))
	if errors.Is(err, ErrDriverArch) {
		return fmt.Errorf("%v。请在本机先安装「%s」的驱动（到打印机厂家官网下载对应型号），装好后再点添加", err, driver)
	}
	if err != nil {
		return err
	}
	if inf != "" {
		if out, err := winsys.RunHidden(5*time.Minute, "pnputil", "/add-driver", inf, "/install"); err != nil &&
			!strings.Contains(out, "已") && !strings.Contains(strings.ToLower(out), "already") {
			return fmt.Errorf("导入驱动包失败: %s", firstLine(out, err))
		}
	}
	if _, err := ps(5*time.Minute, "Add-PrinterDriver -Name "+PSQuote(driver)); err != nil {
		return fmt.Errorf("自动安装驱动「%s」失败（%v）。请在本机先安装这个型号的驱动，再点添加", driver, err)
	}
	return nil
}

// AddLocalPrinter 建端口（RAW 到 127.0.0.1:port，关掉 SNMP）和打印机。
func AddLocalPrinter(name, driver string, port int) error {
	pn := LocalPortName(port)
	script := "if (-not (Get-PrinterPort -Name " + PSQuote(pn) + " -ErrorAction SilentlyContinue)) { " +
		"Add-PrinterPort -Name " + PSQuote(pn) + " -PrinterHostAddress '127.0.0.1' -PortNumber " + strconv.Itoa(port) + " }; " +
		"Add-Printer -Name " + PSQuote(name) + " -DriverName " + PSQuote(driver) + " -PortName " + PSQuote(pn)
	if _, err := ps(2*time.Minute, script); err != nil {
		return fmt.Errorf("添加打印机失败: %v", err)
	}
	return nil
}

// RemoveLocalPrinter 删打印机和端口，不存在也不算错。
func RemoveLocalPrinter(name string, port int) error {
	script := "Remove-Printer -Name " + PSQuote(name) + " -ErrorAction SilentlyContinue; " +
		"Start-Sleep -Milliseconds 500; " +
		"Remove-PrinterPort -Name " + PSQuote(LocalPortName(port)) + " -ErrorAction SilentlyContinue"
	_, err := winsys.RunPowerShell(2*time.Minute, script)
	return err
}

// PrintTestPage 打印 Windows 测试页。
func PrintTestPage(name string) error {
	_, err := winsys.RunHidden(time.Minute, "rundll32", "printui.dll,PrintUIEntry", "/k", "/n", name)
	return err
}

// PrinterExists 本机是否有这个名字的打印机。
func PrinterExists(name string) bool {
	out, err := ps(30*time.Second, "if (Get-Printer -Name "+PSQuote(name)+" -ErrorAction SilentlyContinue) { 'yes' }")
	return err == nil && strings.TrimSpace(out) == "yes"
}
