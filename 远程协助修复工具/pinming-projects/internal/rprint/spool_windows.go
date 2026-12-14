//go:build windows

package rprint

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winspool           = windows.NewLazySystemDLL("winspool.drv")
	procEnumPrinters   = winspool.NewProc("EnumPrintersW")
	procOpenPrinter    = winspool.NewProc("OpenPrinterW")
	procClosePrinter   = winspool.NewProc("ClosePrinter")
	procStartDoc       = winspool.NewProc("StartDocPrinterW")
	procEndDoc         = winspool.NewProc("EndDocPrinter")
	procWritePrinter   = winspool.NewProc("WritePrinter")
	procAbortPrinter   = winspool.NewProc("AbortPrinter")
	procEnumJobs       = winspool.NewProc("EnumJobsW")
	procGetDefaultPrtr = winspool.NewProc("GetDefaultPrinterW")
)

const (
	printerEnumLocal       = 0x2
	printerEnumConnections = 0x4
	jobStatusPrinting      = 0x10
	jobStatusSpooling      = 0x8
)

// printerInfo2 PRINTER_INFO_2W。
type printerInfo2 struct {
	ServerName      *uint16
	PrinterName     *uint16
	ShareName       *uint16
	PortName        *uint16
	DriverName      *uint16
	Comment         *uint16
	Location        *uint16
	DevMode         uintptr
	SepFile         *uint16
	PrintProcessor  *uint16
	Datatype        *uint16
	Parameters      *uint16
	SecurityDesc    uintptr
	Attributes      uint32
	Priority        uint32
	DefaultPriority uint32
	StartTime       uint32
	UntilTime       uint32
	Status          uint32
	Jobs            uint32
	AveragePPM      uint32
}

// jobInfo1 JOB_INFO_1W。
type jobInfo1 struct {
	JobID        uint32
	PrinterName  *uint16
	MachineName  *uint16
	UserName     *uint16
	Document     *uint16
	Datatype     *uint16
	StatusText   *uint16
	Status       uint32
	Priority     uint32
	Position     uint32
	TotalPages   uint32
	PagesPrinted uint32
	Submitted    windows.Systemtime
}

type docInfo1 struct {
	DocName    *uint16
	OutputFile *uint16
	Datatype   *uint16
}

// WinSpooler 本机 Windows 后台打印。
type WinSpooler struct{}

// NewSpooler 本平台的后台打印实现。
func NewSpooler() Spooler { return WinSpooler{} }

func defaultPrinter() string {
	var n uint32
	procGetDefaultPrtr.Call(0, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n)
	r, _, _ := procGetDefaultPrtr.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// Printers 列出本机打印机（含连接到别处的共享打印机）。
func (WinSpooler) Printers() ([]PrinterInfo, error) {
	var needed, returned uint32
	flags := uintptr(printerEnumLocal | printerEnumConnections)
	procEnumPrinters.Call(flags, 0, 2, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		return []PrinterInfo{}, nil
	}
	buf := make([]byte, needed)
	r, _, err := procEnumPrinters.Call(flags, 0, 2, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r == 0 {
		return nil, fmt.Errorf("读取打印机列表失败: %v", err)
	}
	def := defaultPrinter()
	out := make([]PrinterInfo, 0, returned)
	size := unsafe.Sizeof(printerInfo2{})
	for i := uint32(0); i < returned; i++ {
		pi := (*printerInfo2)(unsafe.Pointer(&buf[uintptr(i)*size]))
		name := windows.UTF16PtrToString(pi.PrinterName)
		text, ok := StatusText(pi.Status, pi.Attributes)
		out = append(out, PrinterInfo{
			Name:    name,
			Driver:  windows.UTF16PtrToString(pi.DriverName),
			Port:    windows.UTF16PtrToString(pi.PortName),
			Status:  text,
			Online:  ok,
			Jobs:    int(pi.Jobs),
			Default: strings.EqualFold(name, def),
		})
	}
	return out, nil
}

func openPrinter(name string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var h windows.Handle
	r, _, e := procOpenPrinter.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&h)), 0)
	if r == 0 {
		return 0, fmt.Errorf("打开打印机「%s」失败: %v", name, e)
	}
	return h, nil
}

// PrintRaw 以 RAW 方式把数据原样交给打印机（数据是使用端同型号驱动生成的）。
func (WinSpooler) PrintRaw(printer, doc string, data io.Reader) (int, error) {
	h, err := openPrinter(printer)
	if err != nil {
		return 0, err
	}
	defer procClosePrinter.Call(uintptr(h))

	docName, _ := windows.UTF16PtrFromString(doc)
	raw, _ := windows.UTF16PtrFromString("RAW")
	di := docInfo1{DocName: docName, Datatype: raw}
	job, _, e := procStartDoc.Call(uintptr(h), 1, uintptr(unsafe.Pointer(&di)))
	if job == 0 {
		return 0, fmt.Errorf("建立打印作业失败: %v", e)
	}
	buf := make([]byte, 256*1024)
	for {
		n, rerr := data.Read(buf)
		if n > 0 {
			off := 0
			for off < n {
				var written uint32
				r, _, e := procWritePrinter.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[off])), uintptr(n-off),
					uintptr(unsafe.Pointer(&written)))
				if r == 0 || written == 0 {
					procAbortPrinter.Call(uintptr(h))
					return 0, fmt.Errorf("写入打印机失败: %v", e)
				}
				off += int(written)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			procAbortPrinter.Call(uintptr(h))
			return 0, rerr
		}
	}
	if r, _, e := procEndDoc.Call(uintptr(h)); r == 0 {
		return 0, fmt.Errorf("结束打印作业失败: %v", e)
	}
	return int(job), nil
}

// CurrentDoc 本机这台打印机正在送出的作业名。
func (WinSpooler) CurrentDoc(printer string) (string, string) {
	h, err := openPrinter(printer)
	if err != nil {
		return "", ""
	}
	defer procClosePrinter.Call(uintptr(h))
	var needed, returned uint32
	procEnumJobs.Call(uintptr(h), 0, 64, 1, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		return "", ""
	}
	buf := make([]byte, needed)
	r, _, _ := procEnumJobs.Call(uintptr(h), 0, 64, 1, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r == 0 || returned == 0 {
		return "", ""
	}
	size := unsafe.Sizeof(jobInfo1{})
	var pick *jobInfo1
	for i := uint32(0); i < returned; i++ {
		j := (*jobInfo1)(unsafe.Pointer(&buf[uintptr(i)*size]))
		if j.Status&jobStatusPrinting != 0 {
			pick = j
			break
		}
		if pick == nil || j.Position < pick.Position {
			pick = j
		}
	}
	if pick == nil {
		return "", ""
	}
	return windows.UTF16PtrToString(pick.Document), windows.UTF16PtrToString(pick.UserName)
}

// driverInfo8 DRIVER_INFO_8W（Vista 起都有，Win7 上也能用，不依赖 PowerShell 打印模块）。
type driverInfo8 struct {
	Version              uint32
	Name                 *uint16
	Environment          *uint16
	DriverPath           *uint16
	DataFile             *uint16
	ConfigFile           *uint16
	HelpFile             *uint16
	DependentFiles       *uint16
	MonitorName          *uint16
	DefaultDataType      *uint16
	PreviousNames        *uint16
	DriverDate           windows.Filetime
	DriverVersion        uint64
	MfgName              *uint16
	OEMUrl               *uint16
	HardwareID           *uint16
	Provider             *uint16
	PrintProcessor       *uint16
	VendorSetup          *uint16
	ColorProfiles        *uint16
	InfPath              *uint16
	PrinterDriverAttribs uint32
	CoreDriverDeps       *uint16
	MinInboxDriverDate   windows.Filetime
	MinInboxDriverVer    uint64
}

var procEnumDrivers = winspool.NewProc("EnumPrinterDriversW")

// enumDrivers 本机已装的打印驱动（本机架构）。
func enumDrivers() ([]driverInfo8, []byte, error) {
	var needed, returned uint32
	procEnumDrivers.Call(0, 0, 8, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		return nil, nil, nil
	}
	buf := make([]byte, needed)
	r, _, e := procEnumDrivers.Call(0, 0, 8, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r == 0 {
		return nil, nil, fmt.Errorf("读取驱动列表失败: %v", e)
	}
	out := make([]driverInfo8, returned)
	size := unsafe.Sizeof(driverInfo8{})
	for i := uint32(0); i < returned; i++ {
		out[i] = *(*driverInfo8)(unsafe.Pointer(&buf[uintptr(i)*size]))
	}
	return out, buf, nil // buf 要留着，结构里的字符串指针指向它
}

// DriverPackage 找驱动在驱动库里的位置。
func (WinSpooler) DriverPackage(driver string) (*DriverPkg, error) {
	if driver == "" {
		return nil, errors.New("打印机没有驱动名")
	}
	list, buf, err := enumDrivers()
	if err != nil {
		return nil, err
	}
	defer runtimeKeepAlive(buf)
	for _, d := range list {
		if !strings.EqualFold(windows.UTF16PtrToString(d.Name), driver) {
			continue
		}
		dir, inf, inbox := classifyInf(windows.UTF16PtrToString(d.InfPath))
		return &DriverPkg{Name: driver, Dir: dir, Inf: inf, Inbox: inbox,
			Env: windows.UTF16PtrToString(d.Environment)}, nil
	}
	return nil, fmt.Errorf("本机找不到驱动「%s」", driver)
}

// LocalDriverEnv 本机驱动架构名，和 DRIVER_INFO 里的 Environment 一致。
func LocalDriverEnv() string {
	if runtime.GOARCH == "386" && !isWow64() {
		return "Windows NT x86"
	}
	return "Windows x64"
}

func isWow64() bool {
	var wow bool
	_ = windows.IsWow64Process(windows.CurrentProcess(), &wow)
	return wow
}

func runtimeKeepAlive(b []byte) { runtime.KeepAlive(b) }
