//go:build windows

package guard

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pinming-projects/internal/winsys"
)

// LockDownSystemDir 把 _系统 目录的权限收紧到只有 SYSTEM 和 Administrators。
//
// 这是整个防护里最有效的一条：版本库和回收站放在这个目录下，
// 勒索病毒以登录用户身份运行时既读不到也删不掉，好版本因此能活下来。
// 还原操作走服务（SYSTEM 身份），用户不需要对这个目录有任何权限。
func LockDownSystemDir(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("目录不存在: %s", path)
	}
	// 每个对象直接写入完整 DACL。先修目录再遍历其内容，已有空 DACL
	// 的 meta.db、WAL/SHM 和审计文件也一起恢复；不跟随链接到库外。
	return filepath.WalkDir(path, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("系统目录中包含链接，请先检查其目标: %s", name)
		}
		return setSystemAccess(name, entry.IsDir())
	})
}

// SystemDirLocked 确认 SYSTEM、Administrators 均有完全控制，且没有
// 其他账户的授权。空 DACL 会拒绝所有访问，不能误报为加固成功。
func SystemDirLocked(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		return false
	}
	var system, admins bool
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return false
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if sid != "S-1-5-18" && sid != "S-1-5-32-544" {
			return false
		}
		const fileAllAccess = 0x1f01ff
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || (ace.Mask&windows.GENERIC_ALL == 0 && ace.Mask&fileAllAccess != fileAllAccess) {
			continue
		}
		system = system || sid == "S-1-5-18"
		admins = admins || sid == "S-1-5-32-544"
	}
	return system && admins
}

// ---------------------------------------------------------------------------
// Defender 受控文件夹访问（CFA）
// ---------------------------------------------------------------------------

// Check the commands and active engine before presenting CFA as available.
const cfaProbe = `
$ErrorActionPreference='Stop'
foreach($n in @('Get-MpPreference','Set-MpPreference','Add-MpPreference','Remove-MpPreference','Get-MpComputerStatus')) {
 if (-not (Get-Command $n -ErrorAction SilentlyContinue)) { 'XT_CFA_UNAVAILABLE'; exit 0 }
}
if (-not (Get-Command Set-MpPreference).Parameters.ContainsKey('EnableControlledFolderAccess')) { 'XT_CFA_UNAVAILABLE'; exit 0 }
$engine=Get-MpComputerStatus
if (-not $engine.AMServiceEnabled -or -not $engine.AntivirusEnabled -or -not $engine.RealTimeProtectionEnabled) { 'XT_CFA_INACTIVE'; exit 0 }
`

func cfaUnavailable(out string) string {
	if strings.Contains(out, "XT_CFA_UNAVAILABLE") {
		return "不可用：系统未提供 Defender 受控文件夹功能（组件缺失或系统不支持）"
	}
	if strings.Contains(out, "XT_CFA_INACTIVE") {
		return "不可用：Defender 防病毒或实时保护未运行，可能由其他安全软件接管"
	}
	return ""
}

// EnableCFA 把项目库加入 Defender 受控文件夹访问，并把本服务加入白名单。
//
// 必须用 Add-MpPreference 而不是 Set-MpPreference：后者会把用户已有的
// 受保护目录和白名单程序整个覆盖掉，这是这个 API 最容易踩的坑。
func EnableCFA(protectDir, allowExe string) error {
	script := fmt.Sprintf(`
%s
Set-MpPreference -EnableControlledFolderAccess Enabled
Add-MpPreference -ControlledFolderAccessProtectedFolders %s
Add-MpPreference -ControlledFolderAccessAllowedApplications %s
'ok'`, cfaProbe, psQuote(protectDir), psQuote(allowExe))
	out, err := winsys.RunPowerShell(60*time.Second, script)
	if reason := cfaUnavailable(out); reason != "" {
		return fmt.Errorf("%s；请在 Windows 安全中心检查，此操作不会自动更改其他安全软件", reason)
	}
	if err != nil || !strings.Contains(out, "ok") {
		return fmt.Errorf("启用受控文件夹访问失败: %v (%s)", err, out)
	}
	return nil
}

// DisableCFA 只把本目录和本程序从名单里摘掉，不动全局开关，
// 免得把用户自己配的保护一起关了。
func DisableCFA(protectDir, allowExe string) error {
	script := fmt.Sprintf(`
%s
Remove-MpPreference -ControlledFolderAccessProtectedFolders %s
Remove-MpPreference -ControlledFolderAccessAllowedApplications %s
'ok'`, cfaProbe, psQuote(protectDir), psQuote(allowExe))
	out, err := winsys.RunPowerShell(60*time.Second, script)
	if reason := cfaUnavailable(out); reason != "" {
		return fmt.Errorf("%s", reason)
	}
	return err
}

// CFAStatus 返回受控文件夹访问的当前状态描述。
func CFAStatus(protectDir string) string {
	out, err := winsys.RunPowerShell(20*time.Second,
		cfaProbe+`$p=Get-MpPreference; "$($p.EnableControlledFolderAccess)|$($p.ControlledFolderAccessProtectedFolders -join ';')"`)
	if reason := cfaUnavailable(out); reason != "" {
		return reason
	}
	if err != nil {
		return "查询失败（Defender 可能被第三方杀软接管）"
	}
	parts := strings.SplitN(strings.TrimSpace(out), "|", 2)
	if len(parts) != 2 {
		return "未知"
	}
	mode := parts[0]
	if mode == "0" || strings.EqualFold(mode, "Disabled") {
		return "未启用"
	}
	if mode != "1" && !strings.EqualFold(mode, "Enabled") {
		return "未启用拦截保护（审计或其他模式）"
	}
	matched := false
	for _, folder := range strings.Split(parts[1], ";") {
		if strings.EqualFold(strings.TrimRight(folder, `\/`), strings.TrimRight(protectDir, `\/`)) {
			matched = true
		}
	}
	if matched {
		return "已启用，项目库在保护名单内"
	}
	return "已启用，但项目库不在保护名单内"
}

// ---------------------------------------------------------------------------
// Defender 单文件扫描
// ---------------------------------------------------------------------------

// mpCmdRun Defender 命令行工具的位置。
const mpCmdRun = `C:\Program Files\Windows Defender\MpCmdRun.exe`

// ScanFile 用 Defender 扫单个文件。返回 (干净, 说明)。
// Defender 不可用时返回 (true, 原因)——扫不了不等于有毒，
// 但要把「没扫成」如实写进审计，不能假装扫过了。
func ScanFile(path string) (bool, string) {
	if _, err := os.Stat(mpCmdRun); err != nil {
		return true, "Defender 不可用，本次未扫描"
	}
	out, err := winsys.RunHidden(120*time.Second, mpCmdRun,
		"-Scan", "-ScanType", "3", "-File", path, "-DisableRemediation")
	lower := strings.ToLower(out)
	switch {
	case strings.Contains(lower, "found no threats"), strings.Contains(out, "没有发现威胁"):
		return true, "Defender 扫描通过"
	case strings.Contains(lower, "threat"), strings.Contains(out, "威胁"):
		return false, "Defender 报告发现威胁: " + firstLine(out)
	case err != nil:
		return true, "Defender 扫描未完成（" + err.Error() + "），本次未拦截"
	}
	return true, "Defender 扫描通过"
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i > 0 {
		return s[:i]
	}
	return s
}

// psQuote 把路径包成 PowerShell 单引号字面量，内部单引号翻倍转义。
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
