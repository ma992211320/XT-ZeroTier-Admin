package macprint

import (
	"errors"
	"io"
	"log"
	"strconv"
	"strings"

	"pinming-projects/internal/rprint"
)

var errUserOnly = errors.New("Mac 版只能使用远程打印机，不能共享本机打印机")

// Spooler Mac 上的 rprint.Spooler：只用来取正在送出的作业名（使用端用）。
type Spooler struct{ c *ippClient }

// NewSpooler 连本机 CUPS。
func NewSpooler() *Spooler { return &Spooler{c: newIPPClient()} }

func (s *Spooler) Printers() ([]rprint.PrinterInfo, error)         { return []rprint.PrinterInfo{}, nil }
func (s *Spooler) PrintRaw(string, string, io.Reader) (int, error) { return 0, errUserOnly }
func (s *Spooler) DriverPackage(string) (*rprint.DriverPkg, error) { return nil, errUserOnly }

// CurrentDoc 队列里正在送出的作业名和提交人。
func (s *Spooler) CurrentDoc(queue string) (string, string) {
	j, err := s.c.activeJob(queue)
	if err != nil {
		return "", ""
	}
	return j.get("job-name"), j.get("job-originating-user-name")
}

// JobOptions 队列里正在送出的作业的打印选项，交给 rprint.Forwarder 发给共享端。
// 页码范围、每张多页、方向这些 macOS 生成 PDF 时已经处理好了，这里不再传，免得重复处理。
func (s *Spooler) JobOptions(queue string) (rprint.PDFOptions, bool) {
	j, err := s.c.activeJob(queue)
	if err != nil {
		log.Printf("取打印选项失败（按打印机默认打）: %v", err)
		return rprint.PDFOptions{}, false
	}
	return optionsFromJob(j), true
}

// optionsFromJob IPP 作业属性 → 共享端参数。IPP 标准名优先，没有再看 PPD 选项名。
func optionsFromJob(j ippJob) rprint.PDFOptions {
	o := rprint.PDFOptions{}
	if n := j.int("copies"); n > 1 {
		o.Copies = n
	}
	o.Sides = rprint.NormalizeSides(j.get("sides"))
	if o.Sides == "" {
		o.Sides = rprint.NormalizeSides(j.get("Duplex"))
	}
	o.Media = rprint.NormalizeMedia(j.get("media"))
	if o.Media == "" {
		o.Media = rprint.NormalizeMedia(j.get("PageSize"))
	}
	o.Color = rprint.NormalizeColor(j.get("print-color-mode"))
	if o.Color == "" {
		o.Color = rprint.NormalizeColor(j.get("ColorModel"))
	}
	o.Source = trayNumber(j.get("InputSlot"))
	if o.Source == "" {
		o.Source = trayNumber(j.get("media-source"))
	}
	return o
}

// trayNumber PPD 里的 Tray3 或 IPP 的 tray-3 → "3"（共享端按序号换成它的纸盒名）。自动返回空串。
func trayNumber(s string) string {
	l := strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"tray-", "tray"} {
		if strings.HasPrefix(l, p) {
			if n, err := strconv.Atoi(l[len(p):]); err == nil && n > 0 {
				return strconv.Itoa(n)
			}
		}
	}
	return ""
}
