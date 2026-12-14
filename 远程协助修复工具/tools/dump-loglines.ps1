<#
  dump-loglines.ps1
  在【锁主机本机】运行（只读）。自动从品茗网络锁日志里抓出“会话/在线/断开/Token”等
  关键行样本，供协助方定位真实日志格式，用来把“在线机器”对上官方监控。

  只读文件，不改任何东西。
  用法（锁主机本机）：
    powershell -ExecutionPolicy Bypass -File .\dump-loglines.ps1
  可选：
    -LogDir "D:\品茗软件\品茗网络锁V2.2\log"   日志目录
    -Date   20260827                            指定日期(默认今天)
    -Ip     "192.168.42.120,192.168.42.178"   关注的机器 IP（逗号分隔）
#>
[CmdletBinding()]
param(
    [string]$LogDir = 'D:\品茗软件\品茗网络锁V2.2\log',
    [string]$Date = (Get-Date).ToString('yyyyMMdd'),
    [int]$Tail = 150,
    [int]$MaxKw = 100,
    [string]$Ip = '192.168.42.120,192.168.42.178'
)

$ErrorActionPreference = 'Continue'
try { [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

$reportPath = Join-Path $PSScriptRoot 'dump-loglines-result.txt'
$rep = New-Object System.Collections.ArrayList
function Emit([string]$t) { Write-Host $t; [void]$rep.Add($t) }

# 读取文本，优先按 GBK(本地默认)读，其次 UTF-8
function Read-Lines([string]$path) {
    try {
        $bytes = [IO.File]::ReadAllBytes($path)
        if ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
            return [Text.Encoding]::UTF8.GetString($bytes) -split "`r?`n"
        }
        # 本地默认(中文系统一般是 GBK/936)
        return [Text.Encoding]::Default.GetString($bytes) -split "`r?`n"
    } catch {
        return @()
    }
}

Emit ("抓取日志样本  {0}" -f (Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))
Emit ("日志目录 = {0}" -f $LogDir)
Emit ('=' * 64)

if (-not (Test-Path $LogDir)) {
    Emit ("日志目录不存在。请用 -LogDir 指定真实目录。")
} else {
    # 1) 列出目录里所有 log_*.log（含大小/行数/时间），最多显示最近 15 个
    $allLogs = @(Get-ChildItem -Path $LogDir -Filter 'log_*.log' -ErrorAction SilentlyContinue |
                 Sort-Object LastWriteTime -Descending)
    Emit ("目录内 log_*.log 文件数 = {0}" -f $allLogs.Count)
    Emit ("==== 日志文件清单（最近 15 个）====")
    $cache = @{}
    $inv = @($allLogs | Select-Object -First 15)
    foreach ($f in $inv) {
        $ls = @()
        if ($f.Length -lt 60MB) { $ls = @(Read-Lines $f.FullName); $cache[$f.FullName] = $ls }
        Emit ("  {0}  {1,8:N0} 字节  {2,6} 行  {3}" -f $f.Name, $f.Length, $ls.Count, $f.LastWriteTime.ToString('yyyy-MM-dd HH:mm'))
    }
    Emit ('-' * 64)

    # 2) 选主文件：优先 -Date 指定且非空；否则取最近的“非空”文件
    $primary = $null
    $dateFile = Join-Path $LogDir ("log_{0}.log" -f $Date)
    if ((Test-Path $dateFile)) {
        if (-not $cache.ContainsKey($dateFile)) { $cache[$dateFile] = @(Read-Lines $dateFile) }
        if ($cache[$dateFile].Count -gt 0) { $primary = $dateFile }
    }
    if (-not $primary) {
        foreach ($f in $allLogs) {
            if (-not $cache.ContainsKey($f.FullName)) {
                if ($f.Length -lt 60MB) { $cache[$f.FullName] = @(Read-Lines $f.FullName) } else { $cache[$f.FullName] = @() }
            }
            if ($cache[$f.FullName].Count -gt 0) { $primary = $f.FullName; break }
        }
    }
    Emit ("选用主文件（最近的非空文件）= {0}" -f $primary)

    if ($primary) {
        $lines = @($cache[$primary])
        Emit ("主文件总行数 = {0}" -f $lines.Count)
        Emit ('-' * 64)
        # A) 主文件最近 N 行原文（看真实格式）
        Emit ("==== 主文件最近 {0} 行原文 ====" -f $Tail)
        $start = [Math]::Max(0, $lines.Count - $Tail)
        for ($i = $start; $i -lt $lines.Count; $i++) { if ($lines[$i].Trim()) { Emit $lines[$i] } }
        Emit ('-' * 64)

        # A2) 业务行：登录/会话/授权（剔除后台读锁与 socket 噪声），全天列出
        $bizInc = [regex]'TokenController|SessionManager|申请Token|首次登录|登入|登出|退出|注销|下线|离线|移除|超时|释放|归还|踢|挤下|LockCode|LockSerial|moduleInfos|CheckPower|授权'
        $bizExc = [regex]'ReadInfoFromLock|ReceiveMessage|SendMessage,MsgCmd|你的主机中的软件中止'
        $biz = New-Object System.Collections.ArrayList
        foreach ($l in $lines) { if ($l -and $bizInc.IsMatch($l) -and -not $bizExc.IsMatch($l)) { [void]$biz.Add($l) } }
        Emit ("==== 主文件业务行(登录/会话/授权，全天，共 {0}，取最后 250) ====" -f $biz.Count)
        $sb = [Math]::Max(0, $biz.Count - 250)
        for ($i = $sb; $i -lt $biz.Count; $i++) { Emit $biz[$i] }
        Emit ('-' * 64)
    } else {
        Emit "最近的日志文件都是空的（可能客户端还没连上来）。"
        Emit ('-' * 64)
    }

    # 3) 跨最近 7 个文件搜“会话/在线/Token”关键词，按时间顺序，取最后 MaxKw 条
    $recent = @($allLogs | Select-Object -First 7)
    [array]::Reverse($recent)  # 旧->新，保证时间顺序
    $kw = [regex]'首次开启|最后活动|断开|上线|下线|连接|登录|登入|注销|会话|在线|心跳|客户端|机器|计算机|主机|节点|占用|归还|释放|LAPTOP|DESKTOP|Token|申请'
    $kwHits = New-Object System.Collections.ArrayList
    foreach ($f in $recent) {
        $ls = $null
        if ($cache.ContainsKey($f.FullName)) { $ls = $cache[$f.FullName] }
        elseif ($f.Length -lt 60MB) { $ls = @(Read-Lines $f.FullName) }
        if ($ls) { foreach ($l in $ls) { if ($l -and $kw.IsMatch($l)) { [void]$kwHits.Add(('[' + $f.Name + '] ' + $l)) } } }
    }
    Emit ("==== 会话/在线/Token 关键词行（跨最近7个文件，共 {0}，取最后 {1}）====" -f $kwHits.Count, $MaxKw)
    $s2 = [Math]::Max(0, $kwHits.Count - $MaxKw)
    for ($i = $s2; $i -lt $kwHits.Count; $i++) { Emit $kwHits[$i] }
    Emit ('-' * 64)

    # 4) 跨最近 7 个文件搜关注 IP
    $ips = @($Ip -split ',' | ForEach-Object { $_.Trim() } | Where-Object { $_ })
    if ($ips.Count -gt 0) {
        $ipRx = [regex]([string]::Join('|', ($ips | ForEach-Object { [regex]::Escape($_) })))
        $ipHits = New-Object System.Collections.ArrayList
        foreach ($f in $recent) {
            $ls = $null
            if ($cache.ContainsKey($f.FullName)) { $ls = $cache[$f.FullName] }
            elseif ($f.Length -lt 60MB) { $ls = @(Read-Lines $f.FullName) }
            if ($ls) { foreach ($l in $ls) { if ($l -and $ipRx.IsMatch($l)) { [void]$ipHits.Add(('[' + $f.Name + '] ' + $l)) } } }
        }
        Emit ("==== 含关注 IP ({0}) 的行（跨最近7个文件，共 {1}，取最后 80）====" -f ($ips -join ','), $ipHits.Count)
        $s3 = [Math]::Max(0, $ipHits.Count - 80)
        for ($i = $s3; $i -lt $ipHits.Count; $i++) { Emit $ipHits[$i] }
    }
}

Emit ('=' * 64)

# error.log 尾部小样本（授权段）
$errLog = Join-Path (Split-Path $LogDir -Parent) 'CommonDll\error.log'
Emit ("error.log = {0}" -f $errLog)
if (Test-Path $errLog) {
    $el = @(Read-Lines $errLog)
    Emit ("==== error.log 最后 40 行 ====")
    $s4 = [Math]::Max(0, $el.Count - 40)
    for ($i = $s4; $i -lt $el.Count; $i++) { if ($el[$i].Trim()) { Emit $el[$i] } }
} else {
    Emit "error.log 未找到（若路径不同请忽略）。"
}

# 写带 BOM 的 UTF-8，记事本正常显示中文；写完自动打开
try {
    $utf8bom = New-Object System.Text.UTF8Encoding $true
    [IO.File]::WriteAllLines($reportPath, $rep, $utf8bom)
    Write-Host ''
    Write-Host ("结果已保存: {0}" -f $reportPath)
    try { Start-Process notepad.exe -ArgumentList $reportPath } catch { }
} catch {
    Write-Host ("保存结果文件失败: {0}" -f $_.Exception.Message)
}

Write-Host ''
Write-Host '若屏幕乱码，直接看刚打开的记事本 dump-loglines-result.txt。'
try { Read-Host '完成，按回车键关闭本窗口' } catch { Start-Sleep -Seconds 30 }
