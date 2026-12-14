// Package guard 是储存端的防护层：上传准入、目录 ACL 隔离、
// Defender 受控文件夹访问、上传熔断。
//
// 这一层防的是两件不同的事，别混为一谈：
//  1. 别人中招后把加密文件传上来覆盖好文件 —— 靠准入检查 + 熔断 + 版本库；
//  2. 储存端本机中招后加密整个项目库 —— 靠 ACL 隔离 + 受控文件夹访问。
//
// 纯判定逻辑放本文件，可在任意平台测试；调用 Windows 的部分带平台后缀。
package guard

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
)

// Verdict 一次准入检查的结论。
type Verdict struct {
	OK      bool
	Reason  string // 不放行的原因，会写进审计和拦截记录
	Entropy float64
}

// 可执行与脚本类扩展名。项目资料库里出现这些基本都是意外或恶意，
// 一律拦下；确有需要（比如交付一个安装包）就压进 zip 再传。
var execExts = map[string]bool{
	".exe": true, ".com": true, ".scr": true, ".pif": true, ".cpl": true,
	".msi": true, ".msp": true, ".dll": true, ".sys": true, ".drv": true,
	".bat": true, ".cmd": true, ".ps1": true, ".psm1": true, ".vbs": true,
	".vbe": true, ".js": true, ".jse": true, ".wsf": true, ".wsh": true,
	".hta": true, ".jar": true, ".reg": true, ".lnk": true, ".chm": true,
	".scf": true, ".inf": true, ".application": true, ".gadget": true,
}

// 已知勒索家族常用的加密后缀。这个名单永远不可能全，只当作
// 快速命中的补充，真正兜底的是熔断和版本库。
var ransomExts = map[string]bool{
	".locky": true, ".zepto": true, ".cerber": true, ".crypt": true,
	".crypted": true, ".cryp1": true, ".locked": true, ".encrypted": true,
	".enc": true, ".wncry": true, ".wcry": true, ".wnry": true,
	".djvu": true, ".stop": true, ".phobos": true, ".makop": true,
	".devos": true, ".eking": true, ".mkp": true, ".faust": true,
	".elbie": true, ".bip": true, ".adobe": true, ".java": true,
	".arena": true, ".onion": true, ".globe": true, ".rapid": true,
}

// 勒索信文件名特征（小写子串匹配）。
var ransomNotes = []string{
	"decrypt", "how_to_recover", "howtorecover", "recover_file",
	"readme_for_decrypt", "your_files", "restore_files", "_readme.txt",
	"help_decrypt", "recovery_key", "unlock_files",
}

// 期望是「结构化、可压缩」的扩展名。这类文件如果熵接近满值，
// 极可能已被加密。反过来 zip/docx/jpg/pdf 本身就是压缩格式，
// 熵天然接近 8，对它们做熵检测只会误报，所以不在名单里。
var lowEntropyExpected = map[string]bool{
	".txt": true, ".csv": true, ".log": true, ".xml": true, ".json": true,
	".htm": true, ".html": true, ".md": true, ".ini": true, ".sql": true,
	".dwg": true, ".dxf": true, ".rvt": true, ".doc": true, ".xls": true,
	".ppt": true, ".rtf": true, ".bmp": true, ".wav": true, ".tif": true,
	".tiff": true, ".dbf": true, ".mdb": true,
}

// EntropyAlarm 触发可疑判定的熵阈值（每字节比特数，上限 8）。
const EntropyAlarm = 7.90

// CheckName 只看文件名的快速判定，上传申请阶段就能拦，
// 不必等几个 G 传完。
func CheckName(name string) Verdict {
	lower := strings.ToLower(name)
	ext := filepath.Ext(lower)

	if execExts[ext] {
		return Verdict{Reason: "不允许上传可执行文件或脚本（" + ext + "）。确需传递请先压缩成 zip"}
	}
	if ransomExts[ext] {
		return Verdict{Reason: "文件扩展名 " + ext + " 是已知勒索病毒加密后缀，已拦截"}
	}
	// 双扩展名伪装：报告.pdf.exe 这类，前面已被 execExts 拦住；
	// 这里补一手 report.pdf.locky 之类的组合
	base := strings.TrimSuffix(lower, ext)
	if inner := filepath.Ext(base); inner != "" && ransomExts[inner] {
		return Verdict{Reason: "文件名含勒索加密后缀 " + inner + "，已拦截"}
	}
	for _, kw := range ransomNotes {
		if strings.Contains(lower, kw) {
			return Verdict{Reason: "文件名命中勒索勒索信特征「" + kw + "」，已拦截"}
		}
	}
	return Verdict{OK: true}
}

// CheckContent 看内容的判定：熵异常。只对「本该低熵」的扩展名生效。
//
// 注意这不是杀毒，只能发现「原本是文档、现在变成随机字节」这一种情况。
// 真正的病毒判定交给 Defender（scan_windows.go）。
func CheckContent(name string, sample []byte) Verdict {
	ext := strings.ToLower(filepath.Ext(name))
	e := Entropy(sample)
	if !lowEntropyExpected[ext] {
		return Verdict{OK: true, Entropy: e}
	}
	if len(sample) < 4096 {
		// 太小的样本熵没有统计意义，不判
		return Verdict{OK: true, Entropy: e}
	}
	if e >= EntropyAlarm && !intactContainer(sample) {
		return Verdict{
			Entropy: e,
			Reason: fmt.Sprintf("文件内容看起来已被加密（%s 应为结构化数据，"+
				"实测信息熵 %.2f/8.00），已拦截", ext, e),
		}
	}
	return Verdict{OK: true, Entropy: e}
}

// intactContainer 文件头是否是完好的已知容器格式。
//
// 高熵不一定是被加密：扩展名写 .xls 的 xlsx（本质是 zip）、设了打开密码的
// Office 文档、2004 版以后的 dwg（数据段是压缩的）熵都接近 8。勒索病毒加密
// 时一般连文件头一起破坏，所以文件头完好就放行；只有文件头已坏、内容又近乎
// 随机的才按「已被加密」拦截。只加密文件中段的变种由熔断和版本库兜底。
func intactContainer(b []byte) bool {
	switch {
	case len(b) >= 512 && string(b[:8]) == "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1":
		// OLE 复合文档（xls/doc/ppt/rvt）：再核对版本号、字节序标记和扇区大小，
		// 免得随机数据恰好撞上 8 字节签名
		major := int(b[0x1A]) | int(b[0x1B])<<8
		shift := int(b[0x1E]) | int(b[0x1F])<<8
		return b[0x1C] == 0xFE && b[0x1D] == 0xFF &&
			((major == 3 && shift == 9) || (major == 4 && shift == 12))
	case string(b[:4]) == "PK\x03\x04":
		// zip 容器（扩展名写成 .xls/.doc 的 xlsx/docx）：版本字段应是小数字
		ver := int(b[4]) | int(b[5])<<8
		return ver > 0 && ver <= 63
	case len(b) >= 6 && string(b[:4]) == "AC10" && isDigit(b[4]) && isDigit(b[5]):
		return true // AutoCAD dwg：AC1015、AC1018、AC1032 …
	}
	return false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// Entropy 计算字节样本的香农熵，返回 0~8。
func Entropy(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	var counts [256]int
	for _, c := range b {
		counts[c]++
	}
	n := float64(len(b))
	var h float64
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		h -= p * math.Log2(p)
	}
	return h
}
