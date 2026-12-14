<#
  probe-7800-live.ps1
  在【锁主机本机】运行（只读探测），看品茗网络锁服务 7800 端口有没有
  不需要加密握手、能直接返回实时明文的接口（如 TestGetAllLockInfo / ShowAuth）。

  只发 GET，不改任何东西。命中明文实时数据后，可把该接口升级为 /lockinfo 的权威实时源。

  用法（锁主机本机，普通权限即可）：
    powershell -ExecutionPolicy Bypass -File .\probe-7800-live.ps1
  可选：
    -BaseUrl http://127.0.0.1:7800    服务地址
    -Show 400                          每个响应体打印的最大字符数
#>
[CmdletBinding()]
param(
    [string]$BaseUrl = 'http://127.0.0.1:7800',
    [int]$Show = 400
)

$ErrorActionPreference = 'Continue'
[Net.ServicePointManager]::Expect100Continue = $false

# 统一控制台为 UTF-8，尽量避免中文乱码（失败也不影响，最终看结果文件）
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }
try { $OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

# 结果同时写到脚本同目录的 report 文件，屏幕乱码也能看文件
$reportPath = Join-Path $PSScriptRoot 'probe-7800-result.txt'
$script:report = New-Object System.Collections.ArrayList
# 不用颜色（老机器 -ForegroundColor 有时报错，且控制台易乱码），纯文本输出 + 记录到文件
function Emit([string]$text) {
    Write-Host $text
    [void]$script:report.Add($text)
}

# 候选路径：业务 DLL 里出现过的控制器/方法名，按“可能免加密返回明文”优先排列
$paths = @(
    '/',
    '/api/dog/TestGetAllLockInfo',
    '/api/dog/GetAllLockInfo',
    '/api/dog/ShowAuth',
    '/api/dog/GetAllSoft',
    '/api/service/GetAllLockInfo',
    '/api/service/ShowAuth',
    '/api/home',
    '/api/home/index',
    '/TestGetAllLockInfo',
    '/ShowAuth',
    '/GetAllLockInfo',
    '/api/client/GetOnlineClients',
    '/api/session/GetAllSession',
    '/api/session/GetSessions'
)

function Show-Body([string]$s) {
    if ($null -eq $s) { return '' }
    $t = $s.Trim()
    if ($t.Length -gt $Show) { return ($t.Substring(0, $Show) + ' ...[截断]') }
    return $t
}

Emit ("探测 {0}  （只读 GET）  {1}" -f $BaseUrl, (Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))
Emit ('=' * 60)

foreach ($p in $paths) {
    $url = $BaseUrl.TrimEnd('/') + $p
    $code = ''
    $body = ''
    $ok = $false
    try {
        $resp = Invoke-WebRequest -Uri $url -Method GET -UseBasicParsing -TimeoutSec 6
        $code = [int]$resp.StatusCode
        $body = [string]$resp.Content
        $ok = $true
    } catch {
        $r = $_.Exception.Response
        if ($r) {
            try { $code = [int]$r.StatusCode } catch { }
            try {
                $rs = New-Object IO.StreamReader($r.GetResponseStream())
                $body = $rs.ReadToEnd()
                $rs.Close()
            } catch { }
        } else {
            $code = 'ERR'
            $body = $_.Exception.Message
        }
    }

    $flag = ''
    if ($ok -and $code -eq 200) {
        # 明文实时数据的特征：出现锁号、softid、节点数、机器名等
        if ($body -match 'PMS-\w+|softid|SoftId|NodeCount|ClientIp|LockCode|锁号') {
            $flag = '  <== 疑似明文命中!'
        }
    }
    Emit ("[{0}] {1}{2}" -f $code, $p, $flag)
    if ($body) { Emit ('      ' + (Show-Body $body)) }
}

Emit ('=' * 60)
Emit '标了“疑似明文命中”的行=可能拿到明文实时数据；把该行 URL 和响应发给协助方即可升级 /lockinfo 数据源。'
Emit '全是 401/403/加密乱码 → 7800 只认加密客户端，维持 error.log + 服务日志方案。'

# 写成带 BOM 的 UTF-8，记事本能正确显示中文；写完自动打开
try {
    $utf8bom = New-Object System.Text.UTF8Encoding $true
    [IO.File]::WriteAllLines($reportPath, $script:report, $utf8bom)
    Write-Host ''
    Write-Host ("结果已保存到: {0}" -f $reportPath)
    try { Start-Process notepad.exe -ArgumentList $reportPath } catch { }
} catch {
    Write-Host ("保存结果文件失败: {0}" -f $_.Exception.Message)
}

Write-Host ''
Write-Host '若屏幕是乱码，请直接看刚打开的记事本（probe-7800-result.txt）。'
try { Read-Host '探测完成，按回车键关闭本窗口' } catch { Start-Sleep -Seconds 30 }
