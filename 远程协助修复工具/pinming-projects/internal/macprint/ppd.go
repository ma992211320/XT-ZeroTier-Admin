package macprint

import (
	"fmt"
	"strings"

	"pinming-projects/internal/rprint"
)

// PPD：告诉 macOS 这台打印机直接收 PDF（cupsFilter2 的过滤程序是「-」，即不转换），
// 并在打印对话框里列出共享端打印机支持的双面、纸张、纸盒、彩色。
// 选项值里不需要 PostScript 代码，选了什么由后台服务通过 IPP 读出来发给共享端。
// 正文用 ASCII；中文写在 zh_CN 本地化里（CUPS 规定本地化字符串是 UTF-8）。

type paper struct {
	name string
	w, h int // 单位：点（1/72 英寸）
}

var papers = []paper{
	{"A4", 595, 842}, {"A3", 842, 1191}, {"A5", 420, 595}, {"B5", 516, 729},
	{"Letter", 612, 792}, {"Legal", 612, 1008},
}

// ppdText 去掉 PPD 字符串里不能出现的字符。
func ppdText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '"' || r == ':' || r == '/' || r < 32 {
			return ' '
		}
		return r
	}, s)
}

// BuildPPD 按共享端打印机的能力生成 PPD。caps 为 nil 时按常见能力（双面、彩色、常用纸张，纸盒只有自动）。
func BuildPPD(model string, caps *rprint.PrinterCaps) string {
	if caps == nil {
		caps = &rprint.PrinterCaps{Duplex: true, Color: true}
	}
	media := caps.Media
	if len(media) == 0 {
		media = []string{"A4", "A3", "A5", "B5", "Letter", "Legal"}
	}
	var list []paper
	for _, p := range papers {
		for _, m := range media {
			if strings.EqualFold(p.name, m) {
				list = append(list, p)
			}
		}
	}
	if len(list) == 0 {
		list = papers[:1]
	}
	def := list[0].name
	for _, p := range list {
		if p.name == "A4" {
			def = "A4"
		}
	}
	nick := "XT Remote Print PDF"
	if m := strings.TrimSpace(ppdText(model)); m != "" && isASCII(m) {
		nick = "XT Remote Print - " + m
	}

	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w(`*PPD-Adobe: "4.3"`)
	w(`*FormatVersion: "4.3"`)
	w(`*FileVersion: "1.0"`)
	w(`*LanguageVersion: English`)
	w(`*LanguageEncoding: ISOLatin1`)
	w(`*PCFileName: "XTPDF.PPD"`)
	w(`*Manufacturer: "XT"`)
	w(`*Product: "(XT Remote Print)"`)
	w(`*ModelName: "XT Remote Print PDF"`)
	w(`*ShortNickName: "XT Remote Print PDF"`)
	w(`*NickName: "%s"`, nick)
	w(`*PSVersion: "(3010.000) 0"`)
	w(`*LanguageLevel: "3"`)
	if caps.Color {
		w(`*ColorDevice: True`)
		w(`*DefaultColorSpace: RGB`)
	} else {
		w(`*ColorDevice: False`)
		w(`*DefaultColorSpace: Gray`)
	}
	w(`*FileSystem: False`)
	w(`*Throughput: "1"`)
	w(`*LandscapeOrientation: Plus90`)
	w(`*TTRasterizer: Type42`)
	w(`*cupsVersion: 2.2`)
	w(`*cupsLanguages: "zh_CN"`)
	w(`*cupsManualCopies: False`)
	w(`*cupsFilter2: "application/vnd.cups-pdf application/pdf 0 -"`)
	w(``)

	// 纸张
	w(`*OpenUI *PageSize/Media Size: PickOne`)
	w(`*OrderDependency: 10 AnySetup *PageSize`)
	w(`*DefaultPageSize: %s`, def)
	for _, p := range list {
		w(`*PageSize %s/%s: "<</PageSize[%d %d]>>setpagedevice"`, p.name, p.name, p.w, p.h)
	}
	w(`*CloseUI: *PageSize`)
	w(`*OpenUI *PageRegion: PickOne`)
	w(`*OrderDependency: 10 AnySetup *PageRegion`)
	w(`*DefaultPageRegion: %s`, def)
	for _, p := range list {
		w(`*PageRegion %s/%s: "<</PageSize[%d %d]>>setpagedevice"`, p.name, p.name, p.w, p.h)
	}
	w(`*CloseUI: *PageRegion`)
	w(`*DefaultImageableArea: %s`, def)
	for _, p := range list {
		w(`*ImageableArea %s/%s: "0 0 %d %d"`, p.name, p.name, p.w, p.h)
	}
	w(`*DefaultPaperDimension: %s`, def)
	for _, p := range list {
		w(`*PaperDimension %s/%s: "%d %d"`, p.name, p.name, p.w, p.h)
	}
	w(``)

	// 双面
	if caps.Duplex {
		w(`*OpenUI *Duplex/2-Sided Printing: PickOne`)
		w(`*OrderDependency: 20 AnySetup *Duplex`)
		w(`*DefaultDuplex: None`)
		w(`*Duplex None/Off: "<</Duplex false>>setpagedevice"`)
		w(`*Duplex DuplexNoTumble/Long-Edge (Portrait): "<</Duplex true/Tumble false>>setpagedevice"`)
		w(`*Duplex DuplexTumble/Short-Edge (Landscape): "<</Duplex true/Tumble true>>setpagedevice"`)
		w(`*CloseUI: *Duplex`)
		w(`*zh_CN.Translation Duplex/双面打印: ""`)
		w(`*zh_CN.Duplex None/关闭: ""`)
		w(`*zh_CN.Duplex DuplexNoTumble/长边装订: ""`)
		w(`*zh_CN.Duplex DuplexTumble/短边装订: ""`)
		w(``)
	}

	// 纸盒：TrayN 对应共享端纸盒列表的第 N 个
	w(`*OpenUI *InputSlot/Media Source: PickOne`)
	w(`*OrderDependency: 30 AnySetup *InputSlot`)
	w(`*DefaultInputSlot: Auto`)
	w(`*InputSlot Auto/Automatic: ""`)
	for i := range caps.Sources {
		w(`*InputSlot Tray%d/Tray %d: ""`, i+1, i+1)
	}
	w(`*CloseUI: *InputSlot`)
	w(`*zh_CN.Translation InputSlot/纸张来源: ""`)
	w(`*zh_CN.InputSlot Auto/自动选择: ""`)
	for i, s := range caps.Sources {
		w(`*zh_CN.InputSlot Tray%d/%s: ""`, i+1, ppdText(s))
	}
	w(``)

	// 彩色
	if caps.Color {
		w(`*OpenUI *ColorModel/Color Mode: PickOne`)
		w(`*OrderDependency: 40 AnySetup *ColorModel`)
		w(`*DefaultColorModel: RGB`)
		w(`*ColorModel RGB/Color: ""`)
		w(`*ColorModel Gray/Grayscale: ""`)
		w(`*CloseUI: *ColorModel`)
		w(`*zh_CN.Translation ColorModel/颜色: ""`)
		w(`*zh_CN.ColorModel RGB/彩色: ""`)
		w(`*zh_CN.ColorModel Gray/黑白: ""`)
		w(``)
	}

	w(`*DefaultResolution: 600dpi`)
	w(`*DefaultFont: Courier`)
	w(`*Font Courier: Standard "(002.004S)" Standard ROM`)
	w(`*Font Helvetica: Standard "(001.006S)" Standard ROM`)
	w(`*Font Times-Roman: Standard "(001.007S)" Standard ROM`)
	return b.String()
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 126 {
			return false
		}
	}
	return true
}
