package rprint

import (
	"path/filepath"
	"strings"
)

// 本程序给远程打印机建的端口名前缀。共享端不再把这类打印机共享出去，免得绕圈。

// IsForwardPort 端口是不是本程序建的转发端口。
func IsForwardPort(port string) bool {
	return strings.HasPrefix(strings.ToUpper(port), "XTRP_") || strings.HasPrefix(strings.ToUpper(port), "XTPP_")
}

// winspool PRINTER_STATUS_* 与 PRINTER_ATTRIBUTE_WORK_OFFLINE。
const (
	stPaused     = 0x1
	stError      = 0x2
	stPaperJam   = 0x8
	stPaperOut   = 0x10
	stManualFeed = 0x20
	stPaperProb  = 0x40
	stOffline    = 0x80
	stBusy       = 0x200
	stPrinting   = 0x400
	stBinFull    = 0x800
	stNotAvail   = 0x1000
	stWaiting    = 0x2000
	stProcessing = 0x4000
	stInit       = 0x8000
	stWarmingUp  = 0x10000
	stTonerLow   = 0x20000
	stNoToner    = 0x40000
	stUserInterv = 0x100000
	stDoorOpen   = 0x400000
	stPowerSave  = 0x1000000

	attrWorkOffline = 0x400
)

// StatusText 把状态位翻成中文，返回文字和能否接活。
func StatusText(status, attrs uint32) (string, bool) {
	if attrs&attrWorkOffline != 0 {
		return "脱机", false
	}
	checks := []struct {
		bit  uint32
		text string
		ok   bool
	}{
		{stOffline, "脱机", false},
		{stNotAvail, "不可用", false},
		{stPaperJam, "卡纸", false},
		{stPaperOut, "缺纸", false},
		{stNoToner, "没有墨粉", false},
		{stDoorOpen, "机盖打开", false},
		{stUserInterv, "需要人工处理", false},
		{stPaperProb, "纸张问题", false},
		{stBinFull, "出纸盒满", false},
		{stError, "出错", false},
		{stPaused, "已暂停", false},
		{stManualFeed, "等待手动送纸", true},
		{stPrinting, "正在打印", true},
		{stProcessing, "正在处理", true},
		{stBusy, "忙", true},
		{stWarmingUp, "预热中", true},
		{stInit, "初始化", true},
		{stWaiting, "等待中", true},
		{stTonerLow, "墨粉不足", true},
		{stPowerSave, "节能模式", true},
	}
	for _, c := range checks {
		if status&c.bit != 0 {
			return c.text, c.ok
		}
	}
	return "就绪", true
}

// classifyInf 判断驱动 INF 是不是 Windows 自带的。自带驱动使用端按名字就能装，不用拷文件。
func classifyInf(infPath string) (dir, inf string, inbox bool) {
	if strings.TrimSpace(infPath) == "" {
		return "", "", true
	}
	p := filepath.Clean(strings.ReplaceAll(infPath, "/", `\`))
	inf = filepath.Base(strings.ReplaceAll(p, `\`, "/"))
	dir = strings.TrimSuffix(p, `\`+inf)
	low := strings.ToLower(inf)
	if strings.HasPrefix(low, "ntprint") || strings.HasPrefix(low, "prnms") {
		return dir, inf, true
	}
	if !strings.Contains(strings.ToLower(dir), `driverstore\filerepository`) {
		// 不在驱动库里（比如 C:\Windows\INF\oemXX.inf），拷不出完整的包，只能按名字装
		return dir, inf, true
	}
	return dir, inf, false
}
