<#
  probe-dog.ps1
  运行位置：锁主机（插锁那台）
  作用：只针对 DogManager 做逐步诊断，把每一步的“返回值/完整异常”都打印出来，
        用于定位为什么 GetAllLockInfo 读不到数据。只读，不修改任何品茗文件。

  运行：
    powershell -ExecutionPolicy Bypass -File .\probe-dog.ps1
  可选：
    -InstallDir 'D:\品茗软件\品茗网络锁V2.2'
#>

[CmdletBinding()]
param(
    [string]$InstallDir = 'D:\品茗软件\品茗网络锁V2.2'
)

# 品茗 DLL 为 32 位(x86)，且读锁可能走 ActiveX(需 STA)。若非 32位/非STA则自动重启到 32位 -STA。
$need32 = [Environment]::Is64BitProcess
$needSta = ([System.Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA')
if ($need32 -or $needSta) {
    $ps32 = Join-Path $env:WINDIR 'SysWOW64\WindowsPowerShell\v1.0\powershell.exe'
    if (Test-Path $ps32) {
        Write-Host "重新以 32位 + STA 运行诊断 (当前: 64位=$need32, 非STA=$needSta)..." -ForegroundColor Yellow
        & $ps32 -NoProfile -Sta -ExecutionPolicy Bypass -File $PSCommandPath -InstallDir $InstallDir
        exit $LASTEXITCODE
    } else {
        Write-Host '警告：找不到 32 位 PowerShell。' -ForegroundColor Red
    }
}

Set-StrictMode -Off
$ErrorActionPreference = 'Continue'

$outFile = Join-Path ([Environment]::GetFolderPath('Desktop')) 'pm_dog_probe.txt'
if (-not (Test-Path (Split-Path $outFile))) { $outFile = Join-Path $env:USERPROFILE 'Desktop\pm_dog_probe.txt' }
$sb = New-Object System.Text.StringBuilder
function Log([string]$m) { [void]$sb.AppendLine($m); Write-Host $m }
function LogEx($e) {
    $ex = $e.Exception
    Log ("   !! 异常: " + $ex.GetType().FullName)
    Log ("      Message: " + $ex.Message)
    if ($ex.InnerException) {
        Log ("      Inner  : " + $ex.InnerException.GetType().FullName + " : " + $ex.InnerException.Message)
    }
}

Log ("probe-dog  (" + (Get-Date) + ")")
Log ("InstallDir = $InstallDir")
Log ("进程: 64位=" + [Environment]::Is64BitProcess + "  Apartment=" + [System.Threading.Thread]::CurrentThread.GetApartmentState())
Log ('=' * 70)

$dllDir = Join-Path $InstallDir 'CommonDll'
if (-not (Test-Path $dllDir)) { Log "找不到 CommonDll 目录: $dllDir"; $sb.ToString() | Set-Content -Path $outFile -Encoding UTF8; return }
$env:PATH = "$dllDir;$env:PATH"

$resolve = {
    param($s, $e)
    $name = ($e.Name -split ',')[0]
    $cand = Join-Path $dllDir "$name.dll"
    if (Test-Path $cand) { return [System.Reflection.Assembly]::LoadFrom($cand) }
    return $null
}
[System.AppDomain]::CurrentDomain.add_AssemblyResolve($resolve)

Add-Type -Path (Join-Path $dllDir 'Newtonsoft.Json.dll') -ErrorAction SilentlyContinue
foreach ($d in 'PMSoft.Common.dll', 'PMSoft.CloudCommon.Model.dll', 'PMSoft.NetServer.Lib.dll', 'PMSoft.NetServer.Bll.dll') {
    $p = Join-Path $dllDir $d
    if (Test-Path $p) { try { [void][System.Reflection.Assembly]::LoadFrom($p); Log "  已加载: $d" } catch { Log "  加载失败: $d"; LogEx $_ } }
}

function Find-Type([string]$name) {
    foreach ($asm in [System.AppDomain]::CurrentDomain.GetAssemblies()) {
        try { $t = $asm.GetTypes() | Where-Object { $_ -and $_.Name -eq $name } | Select-Object -First 1; if ($t) { return $t } } catch { }
    }
    return $null
}

$flags = [System.Reflection.BindingFlags]'Public,NonPublic,Instance,Static'

function Invoke-Named($obj, [string]$name, [object[]]$args) {
    $argc = if ($args) { $args.Count } else { 0 }
    $m = $obj.GetType().GetMethods($flags) | Where-Object { $_.Name -eq $name -and $_.GetParameters().Count -eq $argc } | Select-Object -First 1
    if (-not $m) { Log "   (无此方法: $name/$argc)"; return $null }
    return $m.Invoke($obj, $args)
}

Log ''
Log '===== 1) 定位 DogManager 类型 ====='
$t = Find-Type 'DogManager'
if (-not $t) { Log 'DogManager 类型未找到，终止。'; $sb.ToString() | Set-Content -Path $outFile -Encoding UTF8; return }
Log ("  类型: " + $t.FullName)

Log ''
Log '===== 2) 静态工厂取实例 ====='
$dog = $null
foreach ($fn in 'NetLockInstance', 'CtrlLockInstance') {
    $mf = $t.GetMethods($flags) | Where-Object { $_.Name -eq $fn -and $_.IsStatic -and $_.GetParameters().Count -eq 0 } | Select-Object -First 1
    if (-not $mf) { Log "  ${fn}: 未找到"; continue }
    try {
        $o = $mf.Invoke($null, @())
        if ($o) { Log "  ${fn}() -> 实例 OK ($($o.GetType().FullName))"; if (-not $dog) { $dog = $o } }
        else { Log "  ${fn}() -> null" }
    } catch { Log "  ${fn}() 抛异常"; LogEx $_ }
}
if (-not $dog) {
    Log '  两个工厂都没拿到实例，改用无参构造函数...'
    $c = $t.GetConstructors($flags) | Where-Object { $_.GetParameters().Count -eq 0 } | Select-Object -First 1
    if ($c) { try { $dog = $c.Invoke(@()); Log '  ctor() -> 实例 OK' } catch { Log '  ctor() 抛异常'; LogEx $_ } }
}
if (-not $dog) { Log '  无法获得任何实例，终止。'; $sb.ToString() | Set-Content -Path $outFile -Encoding UTF8; return }

Log ''
Log '===== 3) 基础探测 ====='
foreach ($mname in 'CheckLockExistsFast', 'GetLockCode', 'GetCompanyName', 'GetLockSerial') {
    try {
        $r = Invoke-Named $dog $mname @()
        Log ("  $mname() = " + ($r | Out-String).Trim())
    } catch { Log "  $mname() 抛异常"; LogEx $_ }
}

Log ''
Log '===== 4) ReadInfoFromLock 后再读 ====='
try { [void](Invoke-Named $dog 'ReadInfoFromLock' @()); Log '  ReadInfoFromLock() 已执行' } catch { Log '  ReadInfoFromLock() 抛异常'; LogEx $_ }
try { [void](Invoke-Named $dog 'StartLockReadThread' @()); Log '  StartLockReadThread() 已执行，等待 3 秒...'; Start-Sleep -Seconds 3 } catch { Log '  StartLockReadThread() 抛异常'; LogEx $_ }

Log ''
Log '===== 5) GetAllLockInfo 两种参数 ====='
foreach ($arg in 1, 0) {
    try {
        $r = Invoke-Named $dog 'GetAllLockInfo' @([int]$arg)
        if ($null -eq $r) { Log "  GetAllLockInfo($arg) -> null" }
        else {
            $s = [string]$r
            Log ("  GetAllLockInfo($arg) -> 长度 " + $s.Length)
            Log ("  ---- 前3000字符 ----")
            Log ($s.Substring(0, [Math]::Min(3000, $s.Length)))
            Log ("  --------------------")
        }
    } catch { Log "  GetAllLockInfo($arg) 抛异常"; LogEx $_ }
}

Log ''
Log '===== 6) GetLockCodeAndCompanyName / GetAllSoft ====='
try {
    $r = Invoke-Named $dog 'GetLockCodeAndCompanyName' @([int]1)
    Log ("  GetLockCodeAndCompanyName(1) = " + ([string]$r))
} catch { Log '  GetLockCodeAndCompanyName(1) 抛异常'; LogEx $_ }
try {
    $r = Invoke-Named $dog 'GetAllSoft' @()
    if ($null -eq $r) { Log '  GetAllSoft() -> null' }
    else {
        $json = [Newtonsoft.Json.JsonConvert]::SerializeObject($r)
        Log ("  GetAllSoft() -> 长度 " + $json.Length)
        Log ($json.Substring(0, [Math]::Min(3000, $json.Length)))
    }
} catch { Log '  GetAllSoft() 抛异常'; LogEx $_ }

Log ''
Log ("完成。报告文件: $outFile")
$sb.ToString() | Set-Content -Path $outFile -Encoding UTF8
