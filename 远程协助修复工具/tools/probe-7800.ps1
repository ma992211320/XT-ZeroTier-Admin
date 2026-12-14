<#
  probe-7800.ps1
  运行位置：锁主机（插锁、跑着 PMNetService 那台）
  作用：向【本机正在运行的服务】的 7800 端口发请求，命中 TokenController.TestGetAllLockInfo
        等候选接口，打印原始响应；若响应是加密串，则用品茗 DLL 里的解密函数当场还原明文。
        —— 思路：服务进程独占加密狗、能读锁，我们让服务替我们读，再解密。

  只读：只发 GET/POST 查询，不修改任何品茗文件或服务。

  运行：
    powershell -ExecutionPolicy Bypass -File .\probe-7800.ps1
  可选：
    -HostPort '127.0.0.1:7800'
    -InstallDir 'D:\品茗软件\品茗网络锁V2.2'
#>

[CmdletBinding()]
param(
    [string]$HostPort = '127.0.0.1:7800',
    [string]$InstallDir = 'D:\品茗软件\品茗网络锁V2.2',
    [int]$TimeoutSec = 6
)

# 解密需要品茗 32 位 DLL；若当前是 64 位则切到 32 位重启
if ([Environment]::Is64BitProcess) {
    $ps32 = Join-Path $env:WINDIR 'SysWOW64\WindowsPowerShell\v1.0\powershell.exe'
    if (Test-Path $ps32) {
        Write-Host '切到 32 位 PowerShell 运行...' -ForegroundColor Yellow
        & $ps32 -NoProfile -ExecutionPolicy Bypass -File $PSCommandPath -HostPort $HostPort -InstallDir $InstallDir -TimeoutSec $TimeoutSec
        exit $LASTEXITCODE
    }
}

Set-StrictMode -Off
$ErrorActionPreference = 'Continue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 -bor [Net.ServicePointManager]::SecurityProtocol

$outFile = Join-Path ([Environment]::GetFolderPath('Desktop')) 'pm_7800_probe.txt'
if (-not (Test-Path (Split-Path $outFile))) { $outFile = Join-Path $env:USERPROFILE 'Desktop\pm_7800_probe.txt' }
$sb = New-Object System.Text.StringBuilder
function Log([string]$m) { [void]$sb.AppendLine($m); Write-Host $m }

Log ("probe-7800  (" + (Get-Date) + ")")
Log ("Target = http://$HostPort   InstallDir = $InstallDir")
Log ('=' * 70)

# ---------- 尝试加载解密所需 DLL ----------
$decryptor = $null
$authHelperType = $null
$dllDir = Join-Path $InstallDir 'CommonDll'
if (Test-Path $dllDir) {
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
        if (Test-Path $p) { try { [void][System.Reflection.Assembly]::LoadFrom($p) } catch { } }
    }
    function Find-Type([string]$name) {
        foreach ($asm in [System.AppDomain]::CurrentDomain.GetAssemblies()) {
            try { $t = $asm.GetTypes() | Where-Object { $_ -and $_.Name -eq $name } | Select-Object -First 1; if ($t) { return $t } } catch { }
        }
        return $null
    }
    $flags = [System.Reflection.BindingFlags]'Public,NonPublic,Instance,Static'
    # 可实例化的解密器：PrivateSoftAuthorizeMan（有 public 无参 ctor）
    $tPriv = Find-Type 'PrivateSoftAuthorizeMan'
    if ($tPriv) {
        $c = $tPriv.GetConstructors($flags) | Where-Object { $_.GetParameters().Count -eq 0 } | Select-Object -First 1
        if ($c) { try { $decryptor = $c.Invoke(@()); Log '  解密器就绪: PrivateSoftAuthorizeMan' } catch { Log "  解密器实例化失败: $($_.Exception.Message)" } }
    }
    $authHelperType = Find-Type 'AuthHelper'
} else {
    Log "  (未找到 CommonDll，跳过解密，仅打印原始响应)"
}

function Try-Decrypt([string]$text) {
    if (-not $text) { return $null }
    $t = $text.Trim().Trim('"')
    # 1) PrivateSoftAuthorizeMan.DecryptInfo
    if ($decryptor) {
        foreach ($mn in 'DecryptInfo') {
            $m = $decryptor.GetType().GetMethods($flags) | Where-Object { $_.Name -eq $mn -and $_.GetParameters().Count -eq 1 } | Select-Object -First 1
            if ($m) { try { $r = $m.Invoke($decryptor, @($t)); if ($r) { return "[$mn] $r" } } catch { } }
        }
    }
    # 2) AuthHelper.DecryptTokenString (static)
    if ($authHelperType) {
        $m = $authHelperType.GetMethod('DecryptTokenString', $flags)
        if ($m) { try { $r = $m.Invoke($null, @($t)); if ($r) { return "[DecryptTokenString] " + (($r -join ' | ')) } } catch { } }
    }
    return $null
}

function Hit([string]$url, [string]$method = 'GET') {
    Log ''
    Log ("[$method] $url")
    try {
        $resp = Invoke-WebRequest -Uri $url -Method $method -TimeoutSec $TimeoutSec -UseBasicParsing -ErrorAction Stop
        $code = [int]$resp.StatusCode
        $body = [string]$resp.Content
        Log ("   HTTP $code  len=" + $body.Length + "  ctype=" + $resp.Headers['Content-Type'])
        $show = $body.Substring(0, [Math]::Min(1200, $body.Length))
        Log ("   原始: " + $show)
        if ($body.Length -gt 20 -and $body -notmatch '^\s*[\[{]') {
            $dec = Try-Decrypt $body
            if ($dec) {
                $d2 = $dec.Substring(0, [Math]::Min(2000, $dec.Length))
                Log ("   >>> 解密: " + $d2)
            } else {
                Log ("   (解密未成功或不需要解密)")
            }
        }
    } catch {
        $st = $null
        if ($_.Exception.Response) { try { $st = [int]$_.Exception.Response.StatusCode } catch { } }
        Log ("   失败: HTTP $st  " + $_.Exception.Message)
    }
}

$base = "http://$HostPort"

# 首页 / 状态
Hit "$base/"
Hit "$base/api/Home"

# 关键：TokenController.TestGetAllLockInfo（Web API 默认路由 api/{controller}/{action}）
foreach ($p in @(
        "$base/api/Token/TestGetAllLockInfo?readFromLock=1",
        "$base/api/Token/TestGetAllLockInfo?readFromLock=0",
        "$base/Token/TestGetAllLockInfo?readFromLock=1",
        "$base/api/Token/GetAllLockInfo?readFromLock=1",
        "$base/api/Token/TestGetAllLockInfo"
    )) {
    Hit $p 'GET'
}
# 若 GET 405，尝试 POST 一次
Hit "$base/api/Token/TestGetAllLockInfo?readFromLock=1" 'POST'

Log ''
Log ("完成。报告文件: $outFile")
$sb.ToString() | Set-Content -Path $outFile -Encoding UTF8
