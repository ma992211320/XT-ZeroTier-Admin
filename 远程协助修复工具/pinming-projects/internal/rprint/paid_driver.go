package rprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PaidDriver 由 Windows 的 XPS 打印组件提供，自动安装使用本机系统安装源。
const PaidDriver = "Microsoft XPS Document Writer v4"

type paidDriverResult struct {
	Ready         bool   `json:"ready"`
	RestartNeeded bool   `json:"restartNeeded"`
	Failure       bool   `json:"failure"`
	Code          string `json:"code"`
	Message       string `json:"message"`
	Detail        string `json:"detail"`
}
type paidDriverRun func(time.Duration, string) (string, error)

var errPaidDriverRestart = errors.New("Windows 已准备好打印组件，需要重启电脑后生效；请保存工作并重启，之后重新点击添加打印机")

func paidDriverFailure(r paidDriverResult, cause error) error {
	text := strings.ToLower(r.Code + " " + r.Message + " " + r.Detail)
	switch {
	case strings.Contains(text, "0x800f081f"), strings.Contains(text, "0x800f0906"), strings.Contains(text, "0x800f0954"):
		return errors.New("Windows 暂时无法取得打印组件文件，请确认此电脑能够访问 Windows 更新后，再点击添加重试；详情见日志目录 driver-setup.log")
	case strings.Contains(text, "0x800f080c"):
		return errors.New("此 Windows 系统未提供所需的打印组件，自动安装未能完成；详情见日志目录 driver-setup.log")
	case strings.Contains(text, "0x80070005"):
		return errors.New("Windows 拒绝安装打印组件，请确认已允许客户端使用管理员权限；详情见日志目录 driver-setup.log")
	}
	if r.Message != "" && r.Failure {
		return fmt.Errorf("自动准备打印环境失败：%s；详情见日志目录 driver-setup.log", r.Message)
	}
	if cause != nil {
		return errors.New("自动准备打印环境未完成，可能是系统安装超时或受到策略限制；请稍后重试，详情见日志目录 driver-setup.log")
	}
	return errors.New("Windows 打印组件已自动处理，但所需驱动仍未就绪，本次未添加打印机；详情见日志目录 driver-setup.log")
}

// 顺序为检测、尝试本机驱动库、启用组件、再次注册并核验。只有核验通过才允许添加打印机。
func preparePaidDriver(run paidDriverRun, progress func(string)) error {
	report := func(s string) {
		if progress != nil {
			progress(s)
		}
	}
	step := func(timeout time.Duration, script string) (paidDriverResult, error) {
		var result paidDriverResult
		out, err := run(timeout, script)
		if decodeErr := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(out, "\ufeff"))), &result); decodeErr != nil {
			return result, paidDriverFailure(result, decodeErr)
		}
		if err != nil || result.Failure {
			return result, paidDriverFailure(result, err)
		}
		return result, nil
	}
	report("正在检查本机打印环境…")
	result, err := step(45*time.Second, paidDriverProbeScript)
	if err != nil {
		return err
	}
	if result.Ready {
		return nil
	}
	report("正在自动安装本机打印驱动…")
	result, err = step(2*time.Minute, paidDriverRegisterScript)
	if err != nil {
		return err
	}
	if result.Ready {
		return nil
	}
	if result.RestartNeeded {
		return errPaidDriverRestart
	}
	report("正在自动启用 Windows 打印组件，首次可能需要下载系统文件，请保持联网并稍候…")
	result, err = step(15*time.Minute, paidDriverEnableScript)
	if err != nil {
		return err
	}
	if result.RestartNeeded {
		return errPaidDriverRestart
	}
	report("打印组件已准备，正在安装并核验收费打印驱动…")
	result, err = step(2*time.Minute, paidDriverRegisterScript)
	if err != nil {
		return err
	}
	if result.RestartNeeded && !result.Ready {
		return errPaidDriverRestart
	}
	if !result.Ready {
		return paidDriverFailure(result, nil)
	}
	report("打印环境已准备完成，继续添加打印机…")
	return nil
}

const paidDriverPSPrelude = `$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; $WarningPreference='SilentlyContinue';
$driverName='Microsoft XPS Document Writer v4';
function DriverReady { return [bool](Get-PrinterDriver -Name $driverName -ErrorAction SilentlyContinue) }
function Result($value) { $value | ConvertTo-Json -Compress -Depth 5 }
function Failure($record) {
    Result @{failure=$true; code=('0x{0:X8}' -f ($record.Exception.HResult -band 0xffffffffL)); message=$record.Exception.Message; detail=($record | Out-String)}
}
`

const paidDriverProbeScript = paidDriverPSPrelude + `
try {
    $spooler=Get-Service -Name Spooler -ErrorAction Stop
    if ($spooler.Status -ne 'Running') { Start-Service -Name Spooler -ErrorAction Stop; $spooler.WaitForStatus('Running',[TimeSpan]::FromSeconds(25)) }
    Result @{ready=(DriverReady)}
} catch { Failure $_ }
`

const paidDriverRegisterScript = paidDriverPSPrelude + `
try {
    if (DriverReady) { Result @{ready=$true}; return }
    $diagnostics=New-Object 'System.Collections.Generic.List[string]'
    try { Add-PrinterDriver -Name $driverName -ErrorAction Stop | Out-Null } catch { $diagnostics.Add(($_ | Out-String)) }
    if (DriverReady) { Result @{ready=$true}; return }
    # Add-PrinterDriver 的 InfPath 必须指向当前系统的 DriverStore；不复制别台电脑的驱动。
    $repository=Join-Path $env:windir 'System32\DriverStore\FileRepository'
    $folders=@(Get-ChildItem -LiteralPath $repository -Directory -Filter 'prnms*.inf_*' -ErrorAction Stop | Sort-Object LastWriteTime -Descending)
    foreach ($folder in $folders) {
        $infs=@(Get-ChildItem -LiteralPath $folder.FullName -Filter '*.inf' -File -ErrorAction SilentlyContinue)
        foreach ($inf in $infs) {
            if (-not (Select-String -LiteralPath $inf.FullName -SimpleMatch $driverName -Quiet -ErrorAction SilentlyContinue)) { continue }
            try { Add-PrinterDriver -Name $driverName -InfPath $inf.FullName -ErrorAction Stop | Out-Null } catch { $diagnostics.Add(($_ | Out-String)) }
            if (DriverReady) { Result @{ready=$true}; return }
        }
    }
    # 组件已存在但尚未暂存时，只从本机 Windows INF 中暂存匹配的微软 XPS 驱动。
    $systemInf=Join-Path $env:windir 'INF'
    $infs=@(Get-ChildItem -LiteralPath $systemInf -Filter 'prnms*.inf' -File -ErrorAction SilentlyContinue)
    foreach ($inf in $infs) {
        if (-not (Select-String -LiteralPath $inf.FullName -SimpleMatch $driverName -Quiet -ErrorAction SilentlyContinue)) { continue }
        try {
            $nativeOutput=(& (Join-Path $env:windir 'System32\pnputil.exe') /add-driver $inf.FullName 2>&1 | Out-String)
            $nativeCode=$LASTEXITCODE
            $diagnostics.Add($nativeOutput)
            if ($nativeCode -eq 3010) { Result @{ready=$false; restartNeeded=$true; detail=($diagnostics -join [Environment]::NewLine)}; return }
            if ($nativeCode -ne 0) { continue }
            Add-PrinterDriver -Name $driverName -ErrorAction Stop | Out-Null
        } catch { $diagnostics.Add(($_ | Out-String)) }
        if (DriverReady) { Result @{ready=$true}; return }
    }
    Result @{ready=$false; detail=($diagnostics -join [Environment]::NewLine)}
} catch { Failure $_ }
`

const paidDriverEnableScript = paidDriverPSPrelude + `
try {
    $featureName='Printing-XPSServices-Features'
    $getFeature=Get-Command Get-WindowsOptionalFeature -ErrorAction SilentlyContinue
    $enableFeature=Get-Command Enable-WindowsOptionalFeature -ErrorAction SilentlyContinue
    if ($getFeature -and $enableFeature) {
        $feature=Get-WindowsOptionalFeature -Online -FeatureName $featureName -ErrorAction Stop
        $state=[string]$feature.State
        if ($state -eq 'EnablePending' -or $state -eq 'DisablePending') { Result @{restartNeeded=$true}; return }
        if ($state -ne 'Enabled') {
            # 不加 LimitAccess，允许系统从 Windows Update 恢复已移除的组件文件。
            $enabled=Enable-WindowsOptionalFeature -Online -FeatureName $featureName -All -NoRestart -ErrorAction Stop
            if ($enabled.RestartNeeded) { Result @{restartNeeded=$true}; return }
        }
        $verified=Get-WindowsOptionalFeature -Online -FeatureName $featureName -ErrorAction Stop
        if ([string]$verified.State -eq 'EnablePending' -or [string]$verified.State -eq 'DisablePending') { Result @{restartNeeded=$true}; return }
        if ([string]$verified.State -ne 'Enabled') { throw ('Windows component state: '+[string]$verified.State) }
        Result @{ready=(DriverReady)}
    } else {
        # 部分系统缺少 DISM PowerShell 模块，使用系统自带 DISM，仍禁止自动重启。
        $nativeOutput=(& (Join-Path $env:windir 'System32\dism.exe') /Online /Enable-Feature /FeatureName:Printing-XPSServices-Features /All /NoRestart /English 2>&1 | Out-String)
        $nativeCode=$LASTEXITCODE
        if ($nativeCode -eq 3010) { Result @{restartNeeded=$true; detail=$nativeOutput}; return }
        if ($nativeCode -ne 0) { Result @{failure=$true; code=('0x{0:X8}' -f ($nativeCode -band 0xffffffffL)); message='Windows component installation failed'; detail=$nativeOutput}; return }
        Result @{ready=(DriverReady); detail=$nativeOutput}
    }
} catch { Failure $_ }
`
