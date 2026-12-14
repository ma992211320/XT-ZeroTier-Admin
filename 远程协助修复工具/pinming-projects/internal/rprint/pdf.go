package rprint

import (
	"net/url"
	"strconv"
	"strings"
)

// PDF 模式：使用端（Mac 等没有这台打印机驱动的电脑）只发 PDF 和打印选项，
// 共享端用本机已经装好的驱动打印。参数写法沿用 CUPS / IPP，使用端不用翻译。

// PDFOptions 一份 PDF 的打印选项。空值表示按打印机默认。
type PDFOptions struct {
	Copies int    // 1～999，0 表示 1 份
	Sides  string // one-sided / two-sided-long-edge / two-sided-short-edge
	Media  string // A4、A3、A5、B5、Letter、Legal
	Source string // auto、共享端纸盒名，或纸盒序号（从 1 开始，对应 /v1/caps 的 sources）
	Color  string // color / monochrome
	Pages  string // 页码范围，如 1-3,5
	// Fit 按纸张实际可打印区域缩放（SumatraPDF fit），默认 shrink 只缩不放、原尺寸打印。
	// 收费任务不用它：之前"打出来很小"其实是 OpenXPS 被当成图片包（见 paid_oxps.go）。
	Fit bool
}

// PrinterCaps GET /v1/caps 的返回：这台打印机在共享端驱动里支持什么。
type PrinterCaps struct {
	Duplex  bool     `json:"duplex"`
	Color   bool     `json:"color"`
	Media   []string `json:"media"`
	Sources []string `json:"sources"` // 纸盒名，不含「自动」
}

// PDFPrinter 共享端打印 PDF。Windows 上是随安装包带的 SumatraPDF。
type PDFPrinter interface {
	// PrintPDF 打印 path 指向的 PDF。doc 用作作业名。
	PrintPDF(printer, doc, path string, o PDFOptions) error
	// Caps 打印机能力，取不到时返回 nil。
	Caps(printer string) *PrinterCaps
}

var mediaNames = []string{"A3", "A4", "A5", "B5", "Letter", "Legal"}

// NormalizeMedia 把 iso_a4_210x297mm、A4、na_letter_8.5x11in 之类统一成 A4 / Letter；认不出返回空串。
func NormalizeMedia(s string) string {
	l := strings.ToLower(strings.TrimSpace(s))
	if l == "" {
		return ""
	}
	for _, m := range mediaNames {
		k := strings.ToLower(m)
		if l == k || strings.HasPrefix(l, "iso_"+k+"_") || strings.HasPrefix(l, "na_"+k+"_") ||
			strings.HasPrefix(l, "jis_"+k+"_") || strings.HasPrefix(l, k+".") {
			return m
		}
	}
	return ""
}

// NormalizeSides 统一双面写法：IPP 的 sides，或 PPD 的 Duplex 选项值。
func NormalizeSides(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "one-sided", "none", "simplex":
		return "one-sided"
	case "two-sided-long-edge", "duplexnotumble", "duplexlong":
		return "two-sided-long-edge"
	case "two-sided-short-edge", "duplextumble", "duplexshort":
		return "two-sided-short-edge"
	}
	return ""
}

// NormalizeColor 统一彩色写法：IPP 的 print-color-mode，或 PPD 的 ColorModel。
func NormalizeColor(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "color", "rgb", "cmyk", "auto-color":
		return "color"
	case "monochrome", "gray", "grey", "grayscale", "black", "bi-level", "process-monochrome", "auto-monochrome":
		return "monochrome"
	}
	return ""
}

// validPages 页码范围只能是数字、逗号、横杠。
func validPages(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && c != ',' && c != '-' {
			return false
		}
	}
	return true
}

// ParsePDFOptions 从 /v1/print-pdf 的查询参数取选项。不认识的值丢掉，按打印机默认打。
func ParsePDFOptions(q url.Values) PDFOptions {
	o := PDFOptions{
		Sides: NormalizeSides(q.Get("sides")),
		Media: NormalizeMedia(q.Get("media")),
		Color: NormalizeColor(q.Get("color")),
	}
	if n, err := strconv.Atoi(q.Get("copies")); err == nil && n > 1 {
		if n > 999 {
			n = 999
		}
		o.Copies = n
	}
	if src := strings.TrimSpace(q.Get("source")); src != "" && !strings.EqualFold(src, "auto") && len(src) <= 64 {
		o.Source = src
	}
	if p := strings.ReplaceAll(q.Get("pages"), " ", ""); validPages(p) {
		o.Pages = p
	}
	return o
}

// Values 使用端拼查询参数。
func (o PDFOptions) Values() url.Values {
	q := url.Values{}
	if o.Copies > 1 {
		q.Set("copies", strconv.Itoa(o.Copies))
	}
	if o.Sides != "" {
		q.Set("sides", o.Sides)
	}
	if o.Media != "" {
		q.Set("media", o.Media)
	}
	if o.Source != "" {
		q.Set("source", o.Source)
	}
	if o.Color != "" {
		q.Set("color", o.Color)
	}
	if o.Pages != "" {
		q.Set("pages", o.Pages)
	}
	return q
}

// ResolveSource 纸盒序号换成共享端的纸盒名；本来就是名字的原样返回。
func ResolveSource(src string, sources []string) string {
	if n, err := strconv.Atoi(src); err == nil {
		if n >= 1 && n <= len(sources) {
			return sources[n-1]
		}
		return ""
	}
	return src
}

// SumatraSettings 拼 SumatraPDF 的 -print-settings 参数。
// 支持的写法见 https://www.sumatrapdfreader.org/docs/Command-line-arguments
func SumatraSettings(o PDFOptions) string {
	var parts []string
	if o.Pages != "" {
		parts = append(parts, o.Pages)
	}
	switch o.Sides {
	case "one-sided":
		parts = append(parts, "simplex")
	case "two-sided-long-edge":
		parts = append(parts, "duplexlong")
	case "two-sided-short-edge":
		parts = append(parts, "duplexshort")
	}
	switch o.Color {
	case "color":
		parts = append(parts, "color")
	case "monochrome":
		parts = append(parts, "monochrome")
	}
	switch o.Media {
	case "A3", "A4", "A5", "Letter", "Legal": // SumatraPDF 不认 B5，B5 按打印机默认纸张
		parts = append(parts, "paper="+strings.ToLower(o.Media))
	}
	if o.Source != "" && !strings.ContainsAny(o.Source, ",\"") {
		parts = append(parts, "bin="+o.Source)
	}
	if o.Copies >= 1 {
		parts = append(parts, strconv.Itoa(o.Copies)+"x")
	}
	if o.Fit {
		parts = append(parts, "fit")
	}
	return strings.Join(parts, ",")
}
