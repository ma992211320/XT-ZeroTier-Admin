//go:build !windows

package rprint

import (
	"errors"
	"io"
)

var errNotWindows = errors.New("远程打印只支持 Windows")

type otherSpooler struct{}

// NewSpooler 非 Windows 平台没有后台打印。
func NewSpooler() Spooler { return otherSpooler{} }

func (otherSpooler) Printers() ([]PrinterInfo, error)                { return []PrinterInfo{}, nil }
func (otherSpooler) PrintRaw(string, string, io.Reader) (int, error) { return 0, errNotWindows }
func (otherSpooler) DriverPackage(string) (*DriverPkg, error)        { return nil, errNotWindows }
func (otherSpooler) CurrentDoc(string) (string, string)              { return "", "" }

// LocalDriverEnv 非 Windows 平台按 64 位算（只用于测试）。
func LocalDriverEnv() string { return "Windows x64" }

func DriverInstalled(string) bool                             { return false }
func InstallDriver(string, int, string, string, string) error { return errNotWindows }
func AddLocalPrinter(string, string, int) error               { return errNotWindows }
func RemoveLocalPrinter(string, int) error                    { return errNotWindows }
func PrintTestPage(string) error                              { return errNotWindows }
func PrinterExists(string) bool                               { return false }
