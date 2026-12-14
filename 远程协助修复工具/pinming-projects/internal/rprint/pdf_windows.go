//go:build windows

package rprint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PDF 模式在 Windows 上用 SumatraPDF（GPLv3，随安装包原样附带，放在程序目录 pdf\ 下）
// 以命令行静默打印。Win7～11、32/64 位都有对应版本。

var procDeviceCaps = winspool.NewProc("DeviceCapabilitiesW")

const (
	dcPapers      = 2
	dcDuplex      = 7
	dcBinNames    = 12
	dcColorDevice = 32
	binNameLen    = 24

	// pdfTimeout 一份 PDF 交给打印机的最长时间。大图纸几百页也够了。
	pdfTimeout = 10 * time.Minute
)

// DEVMODE 里的纸张编号 → 统一的纸张名。
var paperIDs = map[uint16]string{1: "Letter", 5: "Legal", 8: "A3", 9: "A4", 11: "A5", 13: "B5"}

type sumatraPrinter struct {
	exe string

	mu   sync.Mutex
	caps map[string]capsEntry
}

type capsEntry struct {
	c  *PrinterCaps
	at time.Time
}

// FindSumatra 程序目录下的 pdf\SumatraPDF.exe，没有返回空串。
func FindSumatra() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "pdf", "SumatraPDF.exe")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// NewPDFPrinter 找到 SumatraPDF 才支持 PDF 模式（安装版带，绿色版不带）。
func NewPDFPrinter() PDFPrinter {
	exe := FindSumatra()
	if exe == "" {
		return nil
	}
	return &sumatraPrinter{exe: exe, caps: map[string]capsEntry{}}
}

// safeFileName 作业名做文件名：SumatraPDF 用文件名当打印队列里的文档名。
func safeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	if s == "" {
		s = "远程打印"
	}
	return s
}

func (sp *sumatraPrinter) PrintPDF(printer, doc, path string, o PDFOptions) error {
	dir, err := os.MkdirTemp(filepath.Dir(path), "pdf-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ext := ".pdf"
	if strings.EqualFold(filepath.Ext(path), ".xps") {
		ext = ".xps"
	}
	named := filepath.Join(dir, safeFileName(doc)+ext)
	if err := os.Rename(path, named); err != nil {
		return err
	}

	args := []string{"-appdata", filepath.Join(DataDir(), "sumatra"), "-print-to", printer}
	if s := SumatraSettings(o); s != "" {
		args = append(args, "-print-settings", s)
	}
	args = append(args, "-silent", named)

	ctx, cancel := context.WithTimeout(context.Background(), pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, sp.exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return errors.New("PDF 打印超时")
	}
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("PDF 打印失败: %s", msg)
	}
	return nil
}

func (sp *sumatraPrinter) Caps(printer string) *PrinterCaps {
	sp.mu.Lock()
	if e, ok := sp.caps[printer]; ok && time.Since(e.at) < 5*time.Minute {
		sp.mu.Unlock()
		return e.c
	}
	sp.mu.Unlock()

	c := deviceCaps(printer)
	if c != nil {
		sp.mu.Lock()
		sp.caps[printer] = capsEntry{c: c, at: time.Now()}
		sp.mu.Unlock()
	}
	return c
}

// deviceCaps 从驱动读能力。驱动不答的项按「没有」处理。
func deviceCaps(printer string) *PrinterCaps {
	var port string
	if list, err := (WinSpooler{}).Printers(); err == nil {
		for _, p := range list {
			if strings.EqualFold(p.Name, printer) {
				port = p.Port
				break
			}
		}
	}
	dev, err := windows.UTF16PtrFromString(printer)
	if err != nil {
		return nil
	}
	portPtr, _ := windows.UTF16PtrFromString(port)
	call := func(capability int, out unsafe.Pointer) int32 {
		r, _, _ := procDeviceCaps.Call(uintptr(unsafe.Pointer(dev)), uintptr(unsafe.Pointer(portPtr)),
			uintptr(capability), uintptr(out), 0)
		return int32(r)
	}

	c := &PrinterCaps{Media: []string{}, Sources: []string{}}
	c.Duplex = call(dcDuplex, nil) == 1
	c.Color = call(dcColorDevice, nil) == 1

	if n := call(dcPapers, nil); n > 0 && n < 1024 {
		ids := make([]uint16, n)
		if call(dcPapers, unsafe.Pointer(&ids[0])) > 0 {
			seen := map[string]bool{}
			for _, id := range ids {
				if name, ok := paperIDs[id]; ok && !seen[name] {
					seen[name] = true
					c.Media = append(c.Media, name)
				}
			}
		}
	}
	if n := call(dcBinNames, nil); n > 0 && n < 256 {
		buf := make([]uint16, int(n)*binNameLen)
		if call(dcBinNames, unsafe.Pointer(&buf[0])) > 0 {
			for i := 0; i < int(n); i++ {
				name := strings.TrimSpace(windows.UTF16ToString(buf[i*binNameLen : (i+1)*binNameLen]))
				if name != "" {
					c.Sources = append(c.Sources, name)
				}
			}
		}
	}
	return c
}
